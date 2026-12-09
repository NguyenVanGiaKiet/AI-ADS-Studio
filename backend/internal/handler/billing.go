package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"ai-ads-studio/backend/internal/auth"
	"ai-ads-studio/backend/internal/billing"
	"ai-ads-studio/backend/internal/model"
	"ai-ads-studio/backend/internal/service"

	payos "github.com/payOSHQ/payos-lib-golang/v2"
)

const maxBillingRequestSize = 8 << 10

func (h *Handler) BillingSummary(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Vui lòng đăng nhập để xem thông tin thanh toán.", http.StatusUnauthorized)
		return
	}
	if err := h.reconcileReservations(r.Context(), user); err != nil {
		http.Error(w, "Không thể đối soát số dư video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := h.availableOutputs(r); err != nil {
		http.Error(w, "Không thể cập nhật thời hạn lưu video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	balance, err := h.BillingStore.Summary(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Không thể đọc số dư token: "+err.Error(), http.StatusInternalServerError)
		return
	}
	videosCreated, err := h.BillingStore.VideosCreated(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Không thể đọc thống kê video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"balance":               balance,
			"videosCreated":         videosCreated,
			"videoPackages":         billing.VideoPackages,
			"storageExtensionDays":  billing.StorageExtensionDays,
			"storageExtensionPrice": billing.StorageExtensionPrice,
			"defaultStorageDays":    billing.VideoStorageDays,
			"paymentConfigured":     h.PayOSGateway != nil,
		},
	})
}

func (h *Handler) BillingTransactions(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Vui lòng đăng nhập để xem lịch sử giao dịch.", http.StatusUnauthorized)
		return
	}
	if err := h.reconcileReservations(r.Context(), user); err != nil {
		http.Error(w, "Không thể đối soát số dư video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	transactions, err := h.BillingStore.Transactions(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Không thể tải lịch sử giao dịch: "+err.Error(), http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"data": transactions})
}

func (h *Handler) CreateVideoPackageCheckout(w http.ResponseWriter, r *http.Request) {
	if h.PayOSGateway == nil {
		http.Error(w, "Thanh toán PayOS chưa được cấu hình trên máy chủ.", http.StatusServiceUnavailable)
		return
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Vui lòng đăng nhập để mua gói video.", http.StatusUnauthorized)
		return
	}
	var request struct {
		PackageID string `json:"packageId"`
	}
	if !decodeBillingRequest(w, r, &request) {
		return
	}
	var selected *billing.VideoPackage
	for index := range billing.VideoPackages {
		if billing.VideoPackages[index].ID == request.PackageID {
			selected = &billing.VideoPackages[index]
			break
		}
	}
	if selected == nil {
		http.Error(w, "Gói video không hợp lệ.", http.StatusBadRequest)
		return
	}

	now := time.Now()
	order, err := h.BillingStore.CreatePaymentOrder(r.Context(), user.ID, billing.NewOrderCode(), *selected, now)
	if err != nil {
		http.Error(w, "Không thể tạo giao dịch: "+err.Error(), http.StatusInternalServerError)
		return
	}
	instructions, err := h.PayOSGateway.CreatePaymentLink(r.Context(), order)
	if err != nil {
		if failErr := h.BillingStore.FailOrder(r.Context(), order.OrderCode); failErr != nil {
			log.Printf("[Billing] Could not mark failed checkout %d: %v", order.OrderCode, failErr)
		}
		http.Error(w, "Không thể tạo liên kết PayOS: "+err.Error(), http.StatusBadGateway)
		return
	}
	if err := h.BillingStore.SavePaymentDetails(r.Context(), order.OrderCode, instructions); err != nil {
		log.Printf("[Billing] Could not persist payment instructions for order %d: %v", order.OrderCode, err)
		http.Error(w, "Không thể lưu thông tin thanh toán. Vui lòng liên hệ quản trị viên.", http.StatusInternalServerError)
		return
	}
	setPaymentInstructions(&order, instructions)
	order.CustomerName = user.DisplayName
	respondJSON(w, http.StatusCreated, map[string]any{"data": order})
}

func (h *Handler) CreateStorageCheckout(w http.ResponseWriter, r *http.Request) {
	if h.PayOSGateway == nil {
		http.Error(w, "Thanh toán PayOS chưa được cấu hình trên máy chủ.", http.StatusServiceUnavailable)
		return
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Vui lòng đăng nhập để gia hạn lưu trữ.", http.StatusUnauthorized)
		return
	}
	var request struct {
		VideoID string `json:"videoId"`
	}
	if !decodeBillingRequest(w, r, &request) {
		return
	}
	if request.VideoID == "" {
		http.Error(w, "Cần chọn video muốn gia hạn.", http.StatusBadRequest)
		return
	}

	videos, err := h.availableOutputs(r)
	if err != nil {
		http.Error(w, "Không thể kiểm tra video: "+err.Error(), http.StatusInternalServerError)
		return
	}
	found := false
	for _, video := range videos {
		if video.ID == request.VideoID {
			found = true
			break
		}
	}
	if !found {
		http.Error(w, billing.ErrStorageVideoGone.Error(), http.StatusConflict)
		return
	}

	order, err := h.BillingStore.CreateStorageOrder(r.Context(), user.ID, request.VideoID, billing.NewOrderCode(), time.Now())
	if err != nil {
		writeBillingStoreError(w, err)
		return
	}
	instructions, err := h.PayOSGateway.CreatePaymentLink(r.Context(), order)
	if err != nil {
		if failErr := h.BillingStore.FailOrder(r.Context(), order.OrderCode); failErr != nil {
			log.Printf("[Billing] Could not mark failed storage checkout %d: %v", order.OrderCode, failErr)
		}
		http.Error(w, "Không thể tạo liên kết PayOS: "+err.Error(), http.StatusBadGateway)
		return
	}
	if err := h.BillingStore.SavePaymentDetails(r.Context(), order.OrderCode, instructions); err != nil {
		log.Printf("[Billing] Could not persist payment instructions for order %d: %v", order.OrderCode, err)
		http.Error(w, "Không thể lưu thông tin thanh toán. Vui lòng liên hệ quản trị viên.", http.StatusInternalServerError)
		return
	}
	setPaymentInstructions(&order, instructions)
	order.CustomerName = user.DisplayName
	respondJSON(w, http.StatusCreated, map[string]any{"data": order})
}

func (h *Handler) GetBillingOrder(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Vui lòng đăng nhập để xem giao dịch.", http.StatusUnauthorized)
		return
	}
	orderCode, err := parseOrderCode(r.PathValue("orderCode"))
	if err != nil {
		http.Error(w, "Mã giao dịch không hợp lệ.", http.StatusBadRequest)
		return
	}
	order, err := h.BillingStore.Order(r.Context(), user.ID, orderCode)
	if err != nil {
		writeBillingStoreError(w, err)
		return
	}
	order.CustomerName = user.DisplayName
	respondJSON(w, http.StatusOK, map[string]any{"data": order})
}

func (h *Handler) RefreshBillingOrder(w http.ResponseWriter, r *http.Request) {
	if h.PayOSGateway == nil {
		http.Error(w, "Thanh toán PayOS chưa được cấu hình trên máy chủ.", http.StatusServiceUnavailable)
		return
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "Vui lòng đăng nhập để kiểm tra giao dịch.", http.StatusUnauthorized)
		return
	}
	orderCode, err := parseOrderCode(r.PathValue("orderCode"))
	if err != nil {
		http.Error(w, "Mã giao dịch không hợp lệ.", http.StatusBadRequest)
		return
	}
	order, err := h.BillingStore.Order(r.Context(), user.ID, orderCode)
	if err != nil {
		writeBillingStoreError(w, err)
		return
	}
	if order.Status == "pending" {
		link, err := h.PayOSGateway.PaymentLink(r.Context(), orderCode)
		if err != nil {
			http.Error(w, "Không thể kiểm tra trạng thái PayOS: "+err.Error(), http.StatusBadGateway)
			return
		}
		switch link.Status {
		case payos.PaymentLinkStatusPaid:
			if link.Amount != order.Amount || link.AmountPaid < order.Amount {
				http.Error(w, "Số tiền PayOS xác nhận không khớp giao dịch.", http.StatusConflict)
				return
			}
			order, _, err = h.BillingStore.ApplyVerifiedPayment(r.Context(), orderCode, link.AmountPaid, time.Now())
		case payos.PaymentLinkStatusCancelled:
			err = h.BillingStore.MarkOrderStatus(r.Context(), orderCode, "cancelled")
			order.Status = "cancelled"
		case payos.PaymentLinkStatusExpired:
			err = h.BillingStore.MarkOrderStatus(r.Context(), orderCode, "expired")
			order.Status = "expired"
		}
		if err != nil {
			writeBillingStoreError(w, err)
			return
		}
	}
	order.CustomerName = user.DisplayName
	respondJSON(w, http.StatusOK, map[string]any{"data": order})
}

func setPaymentInstructions(order *billing.Order, instructions billing.PaymentInstructions) {
	order.CheckoutURL = instructions.CheckoutURL
	order.BankBin = instructions.BankBin
	order.AccountName = instructions.AccountName
	order.AccountNo = instructions.AccountNumber
	order.QRCode = instructions.QRCode
}

func (h *Handler) PayOSWebhook(w http.ResponseWriter, r *http.Request) {
	if h.PayOSGateway == nil {
		http.Error(w, "PayOS chưa được cấu hình.", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBillingRequestSize)
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Nội dung webhook không hợp lệ.", http.StatusBadRequest)
		return
	}
	var envelope struct {
		Code    string `json:"code"`
		Success *bool  `json:"success"`
	}
	envelopeJSON, err := json.Marshal(body)
	if err != nil || json.Unmarshal(envelopeJSON, &envelope) != nil {
		http.Error(w, "Nội dung webhook không hợp lệ.", http.StatusBadRequest)
		return
	}
	data, err := h.PayOSGateway.VerifyWebhook(r.Context(), body)
	if err != nil {
		http.Error(w, "Webhook PayOS không hợp lệ.", http.StatusBadRequest)
		return
	}
	if envelope.Code != "00" || envelope.Success == nil || !*envelope.Success || data.Code != "00" {
		respondJSON(w, http.StatusOK, map[string]string{"code": "00", "desc": "ignored"})
		return
	}
	if data.Currency != "" && data.Currency != "VND" {
		http.Error(w, "Đơn vị tiền tệ PayOS không hợp lệ.", http.StatusBadRequest)
		return
	}
	if _, _, err := h.BillingStore.ApplyVerifiedPayment(r.Context(), data.OrderCode, data.Amount, time.Now()); err != nil {
		if errors.Is(err, billing.ErrOrderNotFound) {
			http.Error(w, "Không tìm thấy giao dịch.", http.StatusNotFound)
			return
		}
		log.Printf("[Billing] Could not settle PayOS order %d: %v", data.OrderCode, err)
		http.Error(w, "Không thể hoàn tất giao dịch PayOS.", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"code": "00", "desc": "success"})
}

func (h *Handler) reconcileReservations(ctx context.Context, user auth.User) error {
	reservations, err := h.BillingStore.Reservations(ctx, user.ID)
	if err != nil {
		return err
	}
	remix := h.RemixService
	if tenant, ok := ctx.Value(tenantServicesKey{}).(*service.TenantServices); ok {
		remix = tenant.Remix
	}
	for _, reservation := range reservations {
		task, exists := remix.GetTask(reservation.TaskID)
		if exists && (task.Status == "processing" || task.Status == "pending") {
			continue
		}
		if !exists && time.Since(reservation.CreatedAt) < time.Minute {
			continue
		}
		if err := h.settleTaskTokens(ctx, user, reservation.TaskID, len(remix.GetTaskOutputs(reservation.TaskID))); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) availableOutputs(r *http.Request) ([]model.OutputVideo, error) {
	outputs := h.remixService(r).GetOutputs()
	if h.BillingStore == nil {
		return outputs, nil
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		return nil, fmt.Errorf("account context is missing")
	}
	now := time.Now()
	available := make([]model.OutputVideo, 0, len(outputs))
	for _, output := range outputs {
		expiry, deleted, err := h.BillingStore.EnsureVideoRetention(r.Context(), user.ID, output, now)
		if err != nil {
			return nil, err
		}
		if deleted {
			continue
		}
		output.ExpiresAt = expiry
		isAvailable, err := h.BillingStore.IsFileAvailable(r.Context(), user.ID, output.Filename, now)
		if err != nil {
			return nil, err
		}
		if !isAvailable {
			if !expiry.After(now) {
				if err := h.remixService(r).DeleteOutput(output.ID); err != nil {
					return nil, err
				}
				if err := h.BillingStore.MarkVideoDeleted(r.Context(), user.ID, output.ID); err != nil {
					return nil, err
				}
			}
			continue
		}
		available = append(available, output)
	}
	return available, nil
}

func decodeBillingRequest(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBillingRequestSize)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		http.Error(w, "Dữ liệu thanh toán không hợp lệ.", http.StatusBadRequest)
		return false
	}
	return true
}

func parseOrderCode(value string) (int64, error) {
	orderCode, err := strconv.ParseInt(value, 10, 64)
	if err != nil || orderCode <= 0 {
		return 0, fmt.Errorf("invalid order code")
	}
	return orderCode, nil
}

func writeBillingStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, billing.ErrOrderNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, billing.ErrStorageVideoGone):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, billing.ErrStorageCheckoutPending):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, "Không thể xử lý giao dịch: "+err.Error(), http.StatusInternalServerError)
	}
}
