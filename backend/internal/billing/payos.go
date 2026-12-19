package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	payos "github.com/payOSHQ/payos-lib-golang/v2"
)

type Gateway struct {
	client    *payos.PayOS
	returnURL string
	cancelURL string
}

type PaymentInstructions struct {
	CheckoutURL   string
	BankBin       string
	AccountName   string
	AccountNumber string
	QRCode        string
}

const defaultPayOSRedirectURL = "http://127.0.0.1:8080/"

func NewGatewayFromEnv() (*Gateway, error) {
	clientID := strings.TrimSpace(os.Getenv("PAYOS_CLIENT_ID"))
	apiKey := strings.TrimSpace(os.Getenv("PAYOS_API_KEY"))
	checksumKey := strings.TrimSpace(os.Getenv("PAYOS_CHECKSUM_KEY"))
	returnURL := strings.TrimSpace(os.Getenv("PAYOS_RETURN_URL"))
	cancelURL := strings.TrimSpace(os.Getenv("PAYOS_CANCEL_URL"))
	if clientID == "" && apiKey == "" && checksumKey == "" && returnURL == "" && cancelURL == "" {
		return nil, nil
	}
	if clientID == "" || apiKey == "" || checksumKey == "" {
		return nil, fmt.Errorf("PAYOS_CLIENT_ID, PAYOS_API_KEY, and PAYOS_CHECKSUM_KEY must all be configured")
	}
	if returnURL == "" || returnURL == "https://your-domain.example/billing" {
		returnURL = defaultPayOSRedirectURL
	}
	if cancelURL == "" || cancelURL == "https://your-domain.example/billing" {
		cancelURL = defaultPayOSRedirectURL
	}
	if !validRedirectURL(returnURL) || !validRedirectURL(cancelURL) {
		return nil, fmt.Errorf("PayOS return and cancel URLs must be absolute http or https URLs")
	}

	client, err := payos.NewPayOS(&payos.PayOSOptions{
		ClientId:    clientID,
		ApiKey:      apiKey,
		ChecksumKey: checksumKey,
		Timeout:     15 * time.Second,
		MaxRetries:  1,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize PayOS client: %w", err)
	}
	return &Gateway{client: client, returnURL: returnURL, cancelURL: cancelURL}, nil
}

func NewGateway(client *payos.PayOS, returnURL, cancelURL string) *Gateway {
	return &Gateway{client: client, returnURL: returnURL, cancelURL: cancelURL}
}

func validRedirectURL(value string) bool {
	parsed, err := url.ParseRequestURI(value)
	return err == nil && parsed.IsAbs() && parsed.Host != "" &&
		(parsed.Scheme == "http" || parsed.Scheme == "https")
}

func (g *Gateway) CreatePaymentLink(ctx context.Context, order Order) (PaymentInstructions, error) {
	if g == nil || g.client == nil {
		return PaymentInstructions{}, fmt.Errorf("PayOS chưa được cấu hình")
	}
	expiredAt := int(order.ExpiresAt.Unix())
	link, err := g.client.PaymentRequests.Create(ctx, payos.CreatePaymentLinkRequest{
		OrderCode:   order.OrderCode,
		Amount:      order.Amount,
		Description: order.Description,
		CancelUrl:   g.cancelURL,
		ReturnUrl:   g.returnURL,
		ExpiredAt:   &expiredAt,
		Items: []payos.PaymentLinkItem{{
			Name:     order.Description,
			Quantity: 1,
			Price:    order.Amount,
		}},
	})
	if err != nil {
		return PaymentInstructions{}, fmt.Errorf("create PayOS payment link: %w", err)
	}
	if link.OrderCode != order.OrderCode || link.Amount != order.Amount {
		return PaymentInstructions{}, fmt.Errorf("PayOS returned payment details for a different order or amount")
	}
	if link.Currency != "" && link.Currency != "VND" {
		return PaymentInstructions{}, fmt.Errorf("PayOS returned unsupported currency %q", link.Currency)
	}
	if link.CheckoutUrl == "" || link.QrCode == "" || link.AccountNumber == "" || link.AccountName == "" {
		return PaymentInstructions{}, fmt.Errorf("PayOS returned incomplete QR payment instructions")
	}
	return PaymentInstructions{
		CheckoutURL:   link.CheckoutUrl,
		BankBin:       link.Bin,
		AccountName:   link.AccountName,
		AccountNumber: link.AccountNumber,
		QRCode:        link.QrCode,
	}, nil
}

func (g *Gateway) VerifyWebhook(ctx context.Context, body map[string]any) (*payos.WebhookData, error) {
	if g == nil || g.client == nil {
		return nil, fmt.Errorf("PayOS chưa được cấu hình")
	}
	verified, err := g.client.Webhooks.VerifyData(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("verify PayOS webhook signature: %w", err)
	}
	dataJSON, err := json.Marshal(verified)
	if err != nil {
		return nil, fmt.Errorf("encode verified PayOS webhook data: %w", err)
	}
	var data payos.WebhookData
	if err := json.Unmarshal(dataJSON, &data); err != nil {
		return nil, fmt.Errorf("decode verified PayOS webhook data: %w", err)
	}
	return &data, nil
}

func (g *Gateway) PaymentLink(ctx context.Context, orderCode int64) (*payos.PaymentLink, error) {
	if g == nil || g.client == nil {
		return nil, fmt.Errorf("PayOS chưa được cấu hình")
	}
	link, err := g.client.PaymentRequests.Get(ctx, orderCode)
	if err != nil {
		return nil, fmt.Errorf("get PayOS payment status: %w", err)
	}
	return link, nil
}
