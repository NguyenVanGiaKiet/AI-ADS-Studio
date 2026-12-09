package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"ai-ads-studio/backend/internal/model"

	_ "modernc.org/sqlite"
)

const (
	VideoStorageDays      = 15
	StorageExtensionDays  = 30
	StorageExtensionPrice = 50000
	paymentLinkLifetime   = 30 * time.Minute
	storagePaymentGrace   = 24 * time.Hour
)

var (
	ErrInsufficientTokens     = errors.New("không đủ token để tạo số lượng video đã chọn")
	ErrOrderNotFound          = errors.New("không tìm thấy giao dịch")
	ErrStorageVideoGone       = errors.New("video đã hết hạn hoặc không còn trong kho lưu trữ")
	ErrStorageCheckoutPending = errors.New("video đã có giao dịch gia hạn đang chờ thanh toán")
)

type VideoPackage struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Videos int    `json:"videos"`
	Tokens int    `json:"tokens"`
	Amount int    `json:"amount"`
}

var VideoPackages = []VideoPackage{
	{ID: "video_100", Name: "Khởi đầu", Videos: 100, Tokens: 100, Amount: 349000},
	{ID: "video_200", Name: "Phát triển", Videos: 200, Tokens: 200, Amount: 659000},
	{ID: "video_500", Name: "Chuyên nghiệp", Videos: 500, Tokens: 500, Amount: 1500000},
}

type Balance struct {
	TokensAvailable int `json:"tokensAvailable"`
	TokensReserved  int `json:"tokensReserved"`
	TokensTotal     int `json:"tokensTotal"`
}

type Order struct {
	OrderCode    int64     `json:"orderCode"`
	UserID       string    `json:"-"`
	Type         string    `json:"type"`
	ProductID    string    `json:"productId"`
	Description  string    `json:"description"`
	Amount       int       `json:"amount"`
	Tokens       int       `json:"tokens"`
	VideoID      string    `json:"videoId,omitempty"`
	Status       string    `json:"status"`
	CheckoutURL  string    `json:"checkoutUrl,omitempty"`
	BankBin      string    `json:"bankBin,omitempty"`
	AccountName  string    `json:"accountName,omitempty"`
	AccountNo    string    `json:"accountNumber,omitempty"`
	QRCode       string    `json:"qrCode,omitempty"`
	CustomerName string    `json:"customerName,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

type Transaction struct {
	ID          int64     `json:"id"`
	OrderCode   *int64    `json:"orderCode,omitempty"`
	Type        string    `json:"type"`
	ProductID   string    `json:"productId,omitempty"`
	Description string    `json:"description"`
	Amount      int       `json:"amount"`
	Tokens      int       `json:"tokens"`
	VideoID     string    `json:"videoId,omitempty"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Reservation struct {
	TaskID    string
	Credits   int
	CreatedAt time.Time
}

type ExpiredVideo struct {
	UserID   string
	VideoID  string
	Filename string
}

type Store struct {
	db *sql.DB
}

var lastOrderCode atomic.Int64

func NewOrderCode() int64 {
	for {
		candidate := time.Now().UnixMilli() * 1000
		last := lastOrderCode.Load()
		if candidate <= last {
			candidate = last + 1
		}
		if lastOrderCode.CompareAndSwap(last, candidate) {
			return candidate
		}
	}
}

func NewStore(databasePath string) (*Store, error) {
	if databasePath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(databasePath), 0700); err != nil {
			return nil, fmt.Errorf("create billing database directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		return nil, fmt.Errorf("open billing database: %w", err)
	}
	db.SetMaxOpenConns(1)

	for _, statement := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA journal_mode = WAL",
		`CREATE TABLE IF NOT EXISTS billing_accounts (
			user_id TEXT PRIMARY KEY,
			token_balance INTEGER NOT NULL DEFAULT 0 CHECK (token_balance >= 0),
			tokens_reserved INTEGER NOT NULL DEFAULT 0 CHECK (tokens_reserved >= 0)
		)`,
		`CREATE TABLE IF NOT EXISTS billing_transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id TEXT NOT NULL,
			order_code INTEGER,
			task_id TEXT,
			type TEXT NOT NULL,
			product_id TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL,
			amount INTEGER NOT NULL DEFAULT 0,
			tokens INTEGER NOT NULL DEFAULT 0,
			video_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			checkout_url TEXT NOT NULL DEFAULT '',
			bank_bin TEXT NOT NULL DEFAULT '',
			bank_account_name TEXT NOT NULL DEFAULT '',
			bank_account_number TEXT NOT NULL DEFAULT '',
			qr_code TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL DEFAULT 0,
			paid_at INTEGER
		)`,
		"CREATE UNIQUE INDEX IF NOT EXISTS billing_order_code ON billing_transactions(order_code) WHERE order_code IS NOT NULL",
		"CREATE UNIQUE INDEX IF NOT EXISTS billing_task_usage ON billing_transactions(user_id, task_id) WHERE task_id IS NOT NULL",
		"CREATE UNIQUE INDEX IF NOT EXISTS billing_signup_free_grant ON billing_transactions(user_id) WHERE type = 'signup_free' AND product_id = 'signup_free_tokens'",
		"CREATE INDEX IF NOT EXISTS billing_user_transactions ON billing_transactions(user_id, created_at DESC)",
		`CREATE TABLE IF NOT EXISTS billing_reservations (
			user_id TEXT NOT NULL,
			task_id TEXT NOT NULL,
			credits INTEGER NOT NULL CHECK (credits > 0),
			charged INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'reserved',
			created_at INTEGER NOT NULL,
			settled_at INTEGER,
			PRIMARY KEY (user_id, task_id)
		)`,
		`CREATE TABLE IF NOT EXISTS video_retention (
			user_id TEXT NOT NULL,
			video_id TEXT NOT NULL,
			filename TEXT NOT NULL,
			expires_at INTEGER NOT NULL,
			deleted INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (user_id, video_id)
		)`,
		"CREATE INDEX IF NOT EXISTS video_retention_expiry ON video_retention(deleted, expires_at)",
	} {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("initialize billing database: %w", err)
		}
	}
	for _, column := range []struct {
		name       string
		definition string
	}{
		{name: "bank_bin", definition: "bank_bin TEXT NOT NULL DEFAULT ''"},
		{name: "bank_account_name", definition: "bank_account_name TEXT NOT NULL DEFAULT ''"},
		{name: "bank_account_number", definition: "bank_account_number TEXT NOT NULL DEFAULT ''"},
		{name: "qr_code", definition: "qr_code TEXT NOT NULL DEFAULT ''"},
	} {
		if err := ensureBillingColumn(db, column.name, column.definition); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("migrate payment details: %w", err)
		}
	}

	if databasePath != ":memory:" {
		if err := os.Chmod(databasePath, 0600); err != nil && !os.IsNotExist(err) {
			_ = db.Close()
			return nil, fmt.Errorf("secure billing database file: %w", err)
		}
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

const SignupFreeTokens = 5

func GrantSignupFreeTokens(ctx context.Context, tx *sql.Tx, userID string) error {
	if userID == "" {
		return fmt.Errorf("signup token grant requires an account")
	}

	now := time.Now().Unix()
	result, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO billing_transactions
			(user_id, type, product_id, description, amount, tokens, status, created_at, paid_at)
		VALUES (?, 'signup_free', 'signup_free_tokens', '5 token miễn phí khi đăng ký', 0, ?, 'granted', ?, ?)
	`, userID, SignupFreeTokens, now, now)
	if err != nil {
		return fmt.Errorf("record signup token grant: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check signup token grant: %w", err)
	}
	if inserted == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO billing_accounts (user_id, token_balance) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET token_balance = token_balance + excluded.token_balance
	`, userID, SignupFreeTokens); err != nil {
		return fmt.Errorf("add signup tokens: %w", err)
	}
	return nil
}

func (s *Store) Summary(ctx context.Context, userID string) (Balance, error) {
	if _, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO billing_accounts (user_id) VALUES (?)", userID); err != nil {
		return Balance{}, fmt.Errorf("initialize account balance: %w", err)
	}
	var result Balance
	if err := s.db.QueryRowContext(ctx, `
		SELECT token_balance - tokens_reserved, tokens_reserved, token_balance
		FROM billing_accounts WHERE user_id = ?
	`, userID).Scan(&result.TokensAvailable, &result.TokensReserved, &result.TokensTotal); err != nil {
		return Balance{}, fmt.Errorf("read account balance: %w", err)
	}
	return result, nil
}

func (s *Store) ReserveTokens(ctx context.Context, userID, taskID string, count int) error {
	return s.reserveTokens(ctx, userID, taskID, count, 0)
}

func (s *Store) ReserveTokensWithDevelopmentRefill(ctx context.Context, userID, taskID string, count, refillAmount int) error {
	if refillAmount < 1 {
		return fmt.Errorf("development refill amount must be positive")
	}
	return s.reserveTokens(ctx, userID, taskID, count, refillAmount)
}

func (s *Store) reserveTokens(ctx context.Context, userID, taskID string, count, refillAmount int) error {
	if count < 1 {
		return fmt.Errorf("video count must be positive")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin token reservation: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO billing_accounts (user_id) VALUES (?)", userID); err != nil {
		return fmt.Errorf("initialize account balance: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE billing_accounts
		SET tokens_reserved = tokens_reserved + ?
		WHERE user_id = ? AND token_balance - tokens_reserved >= ?
	`, count, userID, count)
	if err != nil {
		return fmt.Errorf("reserve account tokens: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check token reservation: %w", err)
	}
	if updated != 1 {
		if refillAmount == 0 {
			return ErrInsufficientTokens
		}
		var tokenBalance, tokensReserved int
		if err := tx.QueryRowContext(ctx, `
			SELECT token_balance, tokens_reserved FROM billing_accounts WHERE user_id = ?
		`, userID).Scan(&tokenBalance, &tokensReserved); err != nil {
			return fmt.Errorf("read account balance for development refill: %w", err)
		}
		if tokenBalance != 0 || tokensReserved != 0 {
			return ErrInsufficientTokens
		}
		now := time.Now().Unix()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO billing_transactions
				(user_id, type, product_id, description, amount, tokens, status, created_at, paid_at)
			VALUES (?, 'dev_refill', 'automatic_dev_refill', 'Tự động nạp lại token kiểm thử (development)', 0, ?, 'granted', ?, ?)
		`, userID, refillAmount, now, now); err != nil {
			return fmt.Errorf("record development token refill: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE billing_accounts SET token_balance = token_balance + ? WHERE user_id = ?
		`, refillAmount, userID); err != nil {
			return fmt.Errorf("add development token refill: %w", err)
		}
		result, err = tx.ExecContext(ctx, `
			UPDATE billing_accounts
			SET tokens_reserved = tokens_reserved + ?
			WHERE user_id = ? AND token_balance - tokens_reserved >= ?
		`, count, userID, count)
		if err != nil {
			return fmt.Errorf("reserve refilled development tokens: %w", err)
		}
		updated, err = result.RowsAffected()
		if err != nil {
			return fmt.Errorf("check refilled development token reservation: %w", err)
		}
		if updated != 1 {
			if err := tx.Commit(); err != nil {
				return fmt.Errorf("commit development token refill: %w", err)
			}
			return ErrInsufficientTokens
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO billing_reservations (user_id, task_id, credits, created_at)
		VALUES (?, ?, ?, ?)
	`, userID, taskID, count, time.Now().Unix()); err != nil {
		return fmt.Errorf("record token reservation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit token reservation: %w", err)
	}
	return nil
}

func (s *Store) Reservations(ctx context.Context, userID string) ([]Reservation, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT task_id, credits, created_at
		FROM billing_reservations WHERE user_id = ? AND status = 'reserved'
		ORDER BY created_at ASC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list token reservations: %w", err)
	}
	defer rows.Close()

	var reservations []Reservation
	for rows.Next() {
		var reservation Reservation
		var createdAt int64
		if err := rows.Scan(&reservation.TaskID, &reservation.Credits, &createdAt); err != nil {
			return nil, fmt.Errorf("read token reservation: %w", err)
		}
		reservation.CreatedAt = time.Unix(createdAt, 0)
		reservations = append(reservations, reservation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list token reservations: %w", err)
	}
	return reservations, nil
}

func (s *Store) SettleTask(ctx context.Context, userID, taskID string, successfulVideos int) error {
	return s.settleTask(ctx, userID, taskID, successfulVideos, 0)
}

func (s *Store) SettleTaskWithDevelopmentRefill(ctx context.Context, userID, taskID string, successfulVideos, refillAmount int) error {
	if refillAmount < 1 {
		return fmt.Errorf("development refill amount must be positive")
	}
	return s.settleTask(ctx, userID, taskID, successfulVideos, refillAmount)
}

func (s *Store) settleTask(ctx context.Context, userID, taskID string, successfulVideos, refillAmount int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin token settlement: %w", err)
	}
	defer tx.Rollback()

	var credits int
	var status string
	if err := tx.QueryRowContext(ctx, `
		SELECT credits, status FROM billing_reservations WHERE user_id = ? AND task_id = ?
	`, userID, taskID).Scan(&credits, &status); errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("read token reservation: %w", err)
	}
	if status == "settled" {
		return nil
	}
	if successfulVideos < 0 || successfulVideos > credits {
		return fmt.Errorf("successful video count %d exceeds reservation %d", successfulVideos, credits)
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE billing_accounts
		SET tokens_reserved = tokens_reserved - ?, token_balance = token_balance - ?
		WHERE user_id = ? AND tokens_reserved >= ? AND token_balance >= ?
	`, credits, successfulVideos, userID, credits, successfulVideos)
	if err != nil {
		return fmt.Errorf("settle account tokens: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check token settlement: %w", err)
	}
	if updated != 1 {
		return fmt.Errorf("account token reservation is inconsistent")
	}
	if successfulVideos > 0 {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO billing_transactions
				(user_id, task_id, type, description, tokens, status, created_at, paid_at)
			VALUES (?, ?, 'video_usage', ?, ?, 'paid', ?, ?)
		`, userID, taskID, fmt.Sprintf("Xuất thành công %d video", successfulVideos),
			-successfulVideos, time.Now().Unix(), time.Now().Unix())
		if err != nil {
			return fmt.Errorf("record video token usage: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE billing_reservations SET charged = ?, status = 'settled', settled_at = ?
		WHERE user_id = ? AND task_id = ? AND status = 'reserved'
	`, successfulVideos, time.Now().Unix(), userID, taskID); err != nil {
		return fmt.Errorf("finish token reservation: %w", err)
	}
	if refillAmount > 0 {
		var tokenBalance, tokensReserved int
		if err := tx.QueryRowContext(ctx, `
			SELECT token_balance, tokens_reserved FROM billing_accounts WHERE user_id = ?
		`, userID).Scan(&tokenBalance, &tokensReserved); err != nil {
			return fmt.Errorf("read account balance after task settlement: %w", err)
		}
		if tokenBalance == 0 && tokensReserved == 0 {
			now := time.Now().Unix()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO billing_transactions
					(user_id, type, product_id, description, amount, tokens, status, created_at, paid_at)
				VALUES (?, 'dev_refill', 'automatic_dev_refill', 'Tự động nạp lại token kiểm thử (development)', 0, ?, 'granted', ?, ?)
			`, userID, refillAmount, now, now); err != nil {
				return fmt.Errorf("record development token refill: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE billing_accounts SET token_balance = token_balance + ? WHERE user_id = ?
			`, refillAmount, userID); err != nil {
				return fmt.Errorf("add development token refill: %w", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit token settlement: %w", err)
	}
	return nil
}

func (s *Store) CreateOrder(ctx context.Context, order Order) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO billing_transactions
			(user_id, order_code, type, product_id, description, amount, tokens, video_id, status, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)
	`, order.UserID, order.OrderCode, order.Type, order.ProductID, order.Description, order.Amount,
		order.Tokens, order.VideoID, order.CreatedAt.Unix(), order.ExpiresAt.Unix())
	if err != nil {
		return fmt.Errorf("create payment order: %w", err)
	}
	return nil
}

func (s *Store) SavePaymentDetails(ctx context.Context, orderCode int64, details PaymentInstructions) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE billing_transactions
		SET checkout_url = ?, bank_bin = ?, bank_account_name = ?,
			bank_account_number = ?, qr_code = ?
		WHERE order_code = ? AND status = 'pending'
	`, details.CheckoutURL, details.BankBin, details.AccountName, details.AccountNumber, details.QRCode, orderCode)
	if err != nil {
		return fmt.Errorf("save payment instructions: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("check saved payment instructions: %w", err)
	} else if count != 1 {
		return ErrOrderNotFound
	}
	return nil
}

func (s *Store) FailOrder(ctx context.Context, orderCode int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE billing_transactions SET status = 'failed'
		WHERE order_code = ? AND status = 'pending'
	`, orderCode)
	if err != nil {
		return fmt.Errorf("mark payment order failed: %w", err)
	}
	return nil
}

func (s *Store) Order(ctx context.Context, userID string, orderCode int64) (Order, error) {
	var order Order
	var createdAt, expiresAt int64
	err := s.db.QueryRowContext(ctx, `
		SELECT order_code, user_id, type, product_id, description, amount, tokens, video_id,
			status, checkout_url, bank_bin, bank_account_name, bank_account_number, qr_code,
			created_at, expires_at
		FROM billing_transactions WHERE user_id = ? AND order_code = ?
	`, userID, orderCode).Scan(
		&order.OrderCode, &order.UserID, &order.Type, &order.ProductID, &order.Description,
		&order.Amount, &order.Tokens, &order.VideoID, &order.Status, &order.CheckoutURL,
		&order.BankBin, &order.AccountName, &order.AccountNo, &order.QRCode,
		&createdAt, &expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrOrderNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("read payment order: %w", err)
	}
	order.CreatedAt = time.Unix(createdAt, 0)
	order.ExpiresAt = time.Unix(expiresAt, 0)
	return order, nil
}

func (s *Store) OrderByCode(ctx context.Context, orderCode int64) (Order, error) {
	var order Order
	var createdAt, expiresAt int64
	err := s.db.QueryRowContext(ctx, `
		SELECT order_code, user_id, type, product_id, description, amount, tokens, video_id,
			status, checkout_url, bank_bin, bank_account_name, bank_account_number, qr_code,
			created_at, expires_at
		FROM billing_transactions WHERE order_code = ?
	`, orderCode).Scan(
		&order.OrderCode, &order.UserID, &order.Type, &order.ProductID, &order.Description,
		&order.Amount, &order.Tokens, &order.VideoID, &order.Status, &order.CheckoutURL,
		&order.BankBin, &order.AccountName, &order.AccountNo, &order.QRCode,
		&createdAt, &expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrOrderNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("read payment order: %w", err)
	}
	order.CreatedAt = time.Unix(createdAt, 0)
	order.ExpiresAt = time.Unix(expiresAt, 0)
	return order, nil
}

func (s *Store) ApplyVerifiedPayment(ctx context.Context, orderCode int64, amount int, now time.Time) (Order, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, false, fmt.Errorf("begin payment settlement: %w", err)
	}
	defer tx.Rollback()

	var order Order
	var createdAt, expiresAt int64
	err = tx.QueryRowContext(ctx, `
		SELECT order_code, user_id, type, product_id, description, amount, tokens, video_id,
			status, checkout_url, bank_bin, bank_account_name, bank_account_number, qr_code,
			created_at, expires_at
		FROM billing_transactions WHERE order_code = ?
	`, orderCode).Scan(
		&order.OrderCode, &order.UserID, &order.Type, &order.ProductID, &order.Description,
		&order.Amount, &order.Tokens, &order.VideoID, &order.Status, &order.CheckoutURL,
		&order.BankBin, &order.AccountName, &order.AccountNo, &order.QRCode,
		&createdAt, &expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, false, ErrOrderNotFound
	}
	if err != nil {
		return Order{}, false, fmt.Errorf("read payment order: %w", err)
	}
	order.CreatedAt = time.Unix(createdAt, 0)
	order.ExpiresAt = time.Unix(expiresAt, 0)
	if order.Amount != amount {
		return Order{}, false, fmt.Errorf("payment amount does not match order")
	}
	if order.Status == "paid" {
		return order, false, nil
	}
	if order.Status != "pending" && order.Status != "expired" {
		return Order{}, false, fmt.Errorf("payment order is not payable")
	}

	if order.Type == "storage_renewal" {
		var currentExpiry int64
		var deleted int
		err := tx.QueryRowContext(ctx, `
			SELECT expires_at, deleted FROM video_retention
			WHERE user_id = ? AND video_id = ?
		`, order.UserID, order.VideoID).Scan(&currentExpiry, &deleted)
		if errors.Is(err, sql.ErrNoRows) || deleted != 0 {
			return Order{}, false, ErrStorageVideoGone
		}
		if err != nil {
			return Order{}, false, fmt.Errorf("read video retention: %w", err)
		}
		nextExpiry := now.Unix()
		if currentExpiry > nextExpiry {
			nextExpiry = currentExpiry
		}
		nextExpiry += int64(StorageExtensionDays * 24 * time.Hour / time.Second)
		if _, err := tx.ExecContext(ctx, `
			UPDATE video_retention SET expires_at = ?
			WHERE user_id = ? AND video_id = ? AND deleted = 0
		`, nextExpiry, order.UserID, order.VideoID); err != nil {
			return Order{}, false, fmt.Errorf("extend video retention: %w", err)
		}
	}
	if order.Type == "video_package" {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO billing_accounts (user_id, token_balance) VALUES (?, ?)
			ON CONFLICT(user_id) DO UPDATE SET token_balance = token_balance + excluded.token_balance
		`, order.UserID, order.Tokens); err != nil {
			return Order{}, false, fmt.Errorf("add purchased tokens: %w", err)
		}
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE billing_transactions SET status = 'paid', paid_at = ?
		WHERE order_code = ? AND status IN ('pending', 'expired')
	`, now.Unix(), orderCode)
	if err != nil {
		return Order{}, false, fmt.Errorf("mark payment order paid: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Order{}, false, fmt.Errorf("commit payment settlement: %w", err)
	}
	order.Status = "paid"
	return order, true, nil
}

func (s *Store) MarkOrderStatus(ctx context.Context, orderCode int64, status string) error {
	if status != "cancelled" && status != "expired" && status != "failed" {
		return fmt.Errorf("invalid payment status %q", status)
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE billing_transactions SET status = ?
		WHERE order_code = ? AND status = 'pending'
	`, status, orderCode)
	if err != nil {
		return fmt.Errorf("update payment order status: %w", err)
	}
	return nil
}

func (s *Store) Transactions(ctx context.Context, userID string) ([]Transaction, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, order_code, type, product_id, description, amount, tokens, video_id, status, created_at
		FROM billing_transactions WHERE user_id = ?
		ORDER BY created_at DESC, id DESC LIMIT 200
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list billing transactions: %w", err)
	}
	defer rows.Close()

	var transactions []Transaction
	for rows.Next() {
		var transaction Transaction
		var orderCode sql.NullInt64
		var createdAt int64
		if err := rows.Scan(
			&transaction.ID, &orderCode, &transaction.Type, &transaction.ProductID,
			&transaction.Description, &transaction.Amount, &transaction.Tokens,
			&transaction.VideoID, &transaction.Status, &createdAt,
		); err != nil {
			return nil, fmt.Errorf("read billing transaction: %w", err)
		}
		if orderCode.Valid {
			transaction.OrderCode = &orderCode.Int64
		}
		transaction.CreatedAt = time.Unix(createdAt, 0)
		transactions = append(transactions, transaction)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list billing transactions: %w", err)
	}
	return transactions, nil
}

func (s *Store) VideosCreated(ctx context.Context, userID string) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(-tokens), 0)
		FROM billing_transactions
		WHERE user_id = ? AND type = 'video_usage' AND tokens < 0
	`, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count successfully created videos: %w", err)
	}
	return count, nil
}

func (s *Store) EnsureVideoRetention(ctx context.Context, userID string, video model.OutputVideo, now time.Time) (time.Time, bool, error) {
	expiresAt := video.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = video.CreatedAt.Add(VideoStorageDays * 24 * time.Hour)
		if !expiresAt.After(now) {
			expiresAt = now.Add(VideoStorageDays * 24 * time.Hour)
		}
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO video_retention (user_id, video_id, filename, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, userID, video.ID, filepath.Base(video.Filename), expiresAt.Unix(), video.CreatedAt.Unix())
	if err != nil {
		return time.Time{}, false, fmt.Errorf("initialize video retention: %w", err)
	}
	var storedExpiry int64
	var deleted int
	err = s.db.QueryRowContext(ctx, `
		SELECT expires_at, deleted FROM video_retention WHERE user_id = ? AND video_id = ?
	`, userID, video.ID).Scan(&storedExpiry, &deleted)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read video retention: %w", err)
	}
	return time.Unix(storedExpiry, 0), deleted != 0, nil
}

func (s *Store) IsFileAvailable(ctx context.Context, userID, filename string, now time.Time) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM video_retention
		WHERE user_id = ? AND filename = ? AND deleted = 0
			AND (
				expires_at > ? OR EXISTS (
					SELECT 1 FROM billing_transactions tx
					WHERE tx.user_id = video_retention.user_id
						AND tx.video_id = video_retention.video_id
						AND tx.type = 'storage_renewal'
						AND tx.status = 'pending'
						AND tx.expires_at > ?
				)
			)
	`, userID, filepath.Base(filename), now.Unix(), now.Unix()).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check video retention: %w", err)
	}
	return count > 0, nil
}

func (s *Store) ExpiredVideos(ctx context.Context, now time.Time) ([]ExpiredVideo, error) {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE billing_transactions SET status = 'expired'
		WHERE type IN ('video_package', 'storage_renewal')
			AND status = 'pending' AND expires_at <= ?
	`, now.Unix()); err != nil {
		return nil, fmt.Errorf("expire pending payment orders: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT retention.user_id, retention.video_id, retention.filename
		FROM video_retention AS retention
		WHERE retention.deleted = 0 AND retention.expires_at <= ?
			AND NOT EXISTS (
				SELECT 1 FROM billing_transactions AS tx
				WHERE tx.user_id = retention.user_id
					AND tx.video_id = retention.video_id
					AND tx.type = 'storage_renewal'
					AND tx.status = 'pending'
					AND tx.expires_at > ?
			)
			AND NOT EXISTS (
				SELECT 1 FROM billing_transactions AS tx
				WHERE tx.user_id = retention.user_id
					AND tx.video_id = retention.video_id
					AND tx.type = 'storage_renewal'
					AND tx.status IN ('expired', 'cancelled')
					AND tx.created_at >= ?
			)
	`, now.Unix(), now.Unix(), now.Add(-storagePaymentGrace).Unix())
	if err != nil {
		return nil, fmt.Errorf("list expired videos: %w", err)
	}
	defer rows.Close()

	var videos []ExpiredVideo
	for rows.Next() {
		var video ExpiredVideo
		if err := rows.Scan(&video.UserID, &video.VideoID, &video.Filename); err != nil {
			return nil, fmt.Errorf("read expired video: %w", err)
		}
		videos = append(videos, video)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list expired videos: %w", err)
	}
	return videos, nil
}

func (s *Store) MarkVideoDeleted(ctx context.Context, userID, videoID string) error {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE video_retention SET deleted = 1
		WHERE user_id = ? AND video_id = ?
	`, userID, videoID); err != nil {
		return fmt.Errorf("mark expired video deleted: %w", err)
	}
	return nil
}

func (s *Store) CreatePaymentOrder(ctx context.Context, userID string, orderCode int64, product VideoPackage, now time.Time) (Order, error) {
	order := Order{
		OrderCode:   orderCode,
		UserID:      userID,
		Type:        "video_package",
		ProductID:   product.ID,
		Description: fmt.Sprintf("AdsVideo %d video", product.Videos),
		Amount:      product.Amount,
		Tokens:      product.Tokens,
		Status:      "pending",
		CreatedAt:   now,
		ExpiresAt:   now.Add(paymentLinkLifetime),
	}
	if err := s.CreateOrder(ctx, order); err != nil {
		return Order{}, err
	}
	return order, nil
}

func (s *Store) CreateStorageOrder(ctx context.Context, userID, videoID string, orderCode int64, now time.Time) (Order, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, fmt.Errorf("begin video storage checkout: %w", err)
	}
	defer tx.Rollback()

	var deleted int
	var expiry int64
	err = tx.QueryRowContext(ctx, `
		SELECT expires_at, deleted FROM video_retention WHERE user_id = ? AND video_id = ?
	`, userID, videoID).Scan(&expiry, &deleted)
	if errors.Is(err, sql.ErrNoRows) || deleted != 0 || (err == nil && expiry <= now.Unix()) {
		return Order{}, ErrStorageVideoGone
	}
	if err != nil {
		return Order{}, fmt.Errorf("check video before renewal: %w", err)
	}
	var pending int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM billing_transactions
		WHERE user_id = ? AND video_id = ? AND type = 'storage_renewal'
			AND status = 'pending' AND expires_at > ?
	`, userID, videoID, now.Unix()).Scan(&pending); err != nil {
		return Order{}, fmt.Errorf("check pending storage checkout: %w", err)
	}
	if pending > 0 {
		return Order{}, ErrStorageCheckoutPending
	}
	order := Order{
		OrderCode:   orderCode,
		UserID:      userID,
		Type:        "storage_renewal",
		ProductID:   "storage_30",
		Description: "Gia han luu video",
		Amount:      StorageExtensionPrice,
		VideoID:     videoID,
		Status:      "pending",
		CreatedAt:   now,
		ExpiresAt:   now.Add(paymentLinkLifetime),
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO billing_transactions
			(user_id, order_code, type, product_id, description, amount, tokens, video_id, status, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)
	`, order.UserID, order.OrderCode, order.Type, order.ProductID, order.Description, order.Amount,
		order.Tokens, order.VideoID, order.CreatedAt.Unix(), order.ExpiresAt.Unix()); err != nil {
		return Order{}, fmt.Errorf("create storage renewal order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Order{}, fmt.Errorf("commit storage renewal order: %w", err)
	}
	return order, nil
}

func ensureBillingColumn(db *sql.DB, column, definition string) error {
	rows, err := db.Query("PRAGMA table_info(billing_transactions)")
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var id, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&id, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.Exec("ALTER TABLE billing_transactions ADD COLUMN " + definition)
	return err
}
