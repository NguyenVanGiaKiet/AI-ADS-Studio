package billing

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"ai-ads-studio/backend/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "billing.sqlite"))
	if err != nil {
		t.Fatalf("create billing store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close billing store: %v", err)
		}
	})
	return store
}

func TestVerifiedPackagePaymentAddsTokensOnce(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	now := time.Now()
	order, err := store.CreatePaymentOrder(ctx, "account-a", 123456789, VideoPackages[0], now)
	if err != nil {
		t.Fatalf("create package order: %v", err)
	}

	if _, _, err := store.ApplyVerifiedPayment(ctx, order.OrderCode, order.Amount-1, now); err == nil {
		t.Fatal("payment with mismatched amount was accepted")
	}
	if _, applied, err := store.ApplyVerifiedPayment(ctx, order.OrderCode, order.Amount, now); err != nil || !applied {
		t.Fatalf("settle verified payment: applied=%t err=%v", applied, err)
	}
	if _, applied, err := store.ApplyVerifiedPayment(ctx, order.OrderCode, order.Amount, now); err != nil || applied {
		t.Fatalf("repeat settlement: applied=%t err=%v", applied, err)
	}

	balance, err := store.Summary(ctx, "account-a")
	if err != nil {
		t.Fatalf("read balance: %v", err)
	}
	if balance.TokensAvailable != VideoPackages[0].Tokens {
		t.Fatalf("available tokens = %d, want %d", balance.TokensAvailable, VideoPackages[0].Tokens)
	}
}

func TestSignupFreeTokenGrantIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin token grant: %v", err)
	}
	if err := GrantSignupFreeTokens(ctx, tx, "dev-account"); err != nil {
		t.Fatalf("grant signup tokens: %v", err)
	}
	if err := GrantSignupFreeTokens(ctx, tx, "dev-account"); err != nil {
		t.Fatalf("repeat signup token grant: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit token grant: %v", err)
	}

	balance, err := store.Summary(ctx, "dev-account")
	if err != nil {
		t.Fatalf("read account balance: %v", err)
	}
	if balance.TokensAvailable != SignupFreeTokens {
		t.Fatalf("available tokens = %d, want %d", balance.TokensAvailable, SignupFreeTokens)
	}
}

func TestDevelopmentRefillOnlyOccursAfterBalanceIsExhausted(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin initial token grant: %v", err)
	}
	if err := GrantSignupFreeTokens(ctx, tx, "dev-account"); err != nil {
		t.Fatalf("grant initial signup tokens: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit initial token grant: %v", err)
	}

	if err := store.ReserveTokens(ctx, "dev-account", "task-partial", 1); err != nil {
		t.Fatalf("reserve initial tokens: %v", err)
	}
	if err := store.SettleTaskWithDevelopmentRefill(ctx, "dev-account", "task-partial", 1, 10); err != nil {
		t.Fatalf("settle initial task: %v", err)
	}
	if err := store.ReserveTokens(ctx, "dev-account", "task-too-large", 10); !errors.Is(err, ErrInsufficientTokens) {
		t.Fatalf("reserve more than remaining balance: err=%v, want insufficient tokens", err)
	}
	balance, err := store.Summary(ctx, "dev-account")
	if err != nil {
		t.Fatalf("read balance after partial use: %v", err)
	}
	if balance.TokensAvailable != 4 {
		t.Fatalf("available tokens after partial use = %d, want 4", balance.TokensAvailable)
	}

	if err := store.ReserveTokens(ctx, "dev-account", "task-rest", 4); err != nil {
		t.Fatalf("reserve remaining tokens: %v", err)
	}
	if err := store.SettleTaskWithDevelopmentRefill(ctx, "dev-account", "task-rest", 4, 10); err != nil {
		t.Fatalf("settle remaining task: %v", err)
	}
	balance, err = store.Summary(ctx, "dev-account")
	if err != nil {
		t.Fatalf("read refilled balance: %v", err)
	}
	if balance.TokensAvailable != 10 || balance.TokensTotal != 10 {
		t.Fatalf("balance after automatic refill = %+v, want 10 available and 10 total", balance)
	}
	if err := store.ReserveTokens(ctx, "dev-account", "task-refilled", 1); err != nil {
		t.Fatalf("reserve after automatic refill: %v", err)
	}
	balance, err = store.Summary(ctx, "dev-account")
	if err != nil {
		t.Fatalf("read balance after refill use: %v", err)
	}
	if balance.TokensAvailable != 9 || balance.TokensTotal != 10 {
		t.Fatalf("balance after refill use = %+v, want 9 available and 10 total", balance)
	}
}

func TestPaymentInstructionsPersistAndRemainAccountScoped(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	order, err := store.CreatePaymentOrder(ctx, "account-a", 123456780, VideoPackages[0], time.Now())
	if err != nil {
		t.Fatalf("create package order: %v", err)
	}
	instructions := PaymentInstructions{
		CheckoutURL:   "https://payos.example/checkout",
		BankBin:       "970422",
		AccountName:   "ADS VIDEO",
		AccountNumber: "123456789",
		QRCode:        "000201010212...",
	}
	if err := store.SavePaymentDetails(ctx, order.OrderCode, instructions); err != nil {
		t.Fatalf("save payment instructions: %v", err)
	}

	savedOrder, err := store.Order(ctx, "account-a", order.OrderCode)
	if err != nil {
		t.Fatalf("read saved order: %v", err)
	}
	if savedOrder.CheckoutURL != instructions.CheckoutURL ||
		savedOrder.BankBin != instructions.BankBin ||
		savedOrder.AccountName != instructions.AccountName ||
		savedOrder.AccountNo != instructions.AccountNumber ||
		savedOrder.QRCode != instructions.QRCode {
		t.Fatalf("saved payment details = %+v", savedOrder)
	}
	if _, err := store.Order(ctx, "account-b", order.OrderCode); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("read order for another account error = %v, want ErrOrderNotFound", err)
	}
}

func TestPaymentInstructionColumnsMigrateExistingDatabase(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "billing-legacy.sqlite")
	legacyDB, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open legacy billing database: %v", err)
	}
	if _, err := legacyDB.Exec(`
		CREATE TABLE billing_transactions (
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
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL DEFAULT 0,
			paid_at INTEGER
		)
	`); err != nil {
		t.Fatalf("create legacy billing table: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy billing database: %v", err)
	}

	store, err := NewStore(databasePath)
	if err != nil {
		t.Fatalf("migrate billing payment columns: %v", err)
	}
	defer store.Close()
	order, err := store.CreatePaymentOrder(context.Background(), "account-a", 123456781, VideoPackages[0], time.Now())
	if err != nil {
		t.Fatalf("create order after migration: %v", err)
	}
	details := PaymentInstructions{
		CheckoutURL:   "https://payos.example/checkout",
		AccountName:   "ADS VIDEO",
		AccountNumber: "123456789",
		QRCode:        "000201010212...",
	}
	if err := store.SavePaymentDetails(context.Background(), order.OrderCode, details); err != nil {
		t.Fatalf("save payment details after migration: %v", err)
	}
	migratedOrder, err := store.Order(context.Background(), "account-a", order.OrderCode)
	if err != nil {
		t.Fatalf("read migrated order: %v", err)
	}
	if migratedOrder.QRCode != details.QRCode || migratedOrder.AccountNo != details.AccountNumber {
		t.Fatalf("payment details after migration = %+v", migratedOrder)
	}
}

func TestTaskSettlementChargesOnlySuccessfulVideos(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	now := time.Now()
	order, err := store.CreatePaymentOrder(ctx, "account-a", 234567890, VideoPackages[0], now)
	if err != nil {
		t.Fatalf("create package order: %v", err)
	}
	if _, _, err := store.ApplyVerifiedPayment(ctx, order.OrderCode, order.Amount, now); err != nil {
		t.Fatalf("settle package order: %v", err)
	}
	if err := store.ReserveTokens(ctx, "account-a", "task-a", 3); err != nil {
		t.Fatalf("reserve tokens: %v", err)
	}
	if err := store.SettleTask(ctx, "account-a", "task-a", 2); err != nil {
		t.Fatalf("settle task: %v", err)
	}
	if err := store.SettleTask(ctx, "account-a", "task-a", 2); err != nil {
		t.Fatalf("repeat task settlement: %v", err)
	}

	balance, err := store.Summary(ctx, "account-a")
	if err != nil {
		t.Fatalf("read balance: %v", err)
	}
	if balance.TokensAvailable != VideoPackages[0].Tokens-2 || balance.TokensReserved != 0 {
		t.Fatalf("balance after task = %+v, want %d available and no reserved tokens", balance, VideoPackages[0].Tokens-2)
	}
	videosCreated, err := store.VideosCreated(ctx, "account-a")
	if err != nil {
		t.Fatalf("count created videos: %v", err)
	}
	if videosCreated != 2 {
		t.Fatalf("created videos = %d, want 2", videosCreated)
	}
}

func TestStoragePaymentExtendsOnlySelectedVideo(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	now := time.Now().Truncate(time.Second)
	videoA := model.OutputVideo{
		ID:        "video-a",
		Filename:  "video-a.mp4",
		CreatedAt: now,
		ExpiresAt: now.Add(24 * time.Hour),
	}
	videoB := model.OutputVideo{
		ID:        "video-b",
		Filename:  "video-b.mp4",
		CreatedAt: now,
		ExpiresAt: now.Add(48 * time.Hour),
	}
	expiryA, _, err := store.EnsureVideoRetention(ctx, "account-a", videoA, now)
	if err != nil {
		t.Fatalf("initialize video A retention: %v", err)
	}
	expiryB, _, err := store.EnsureVideoRetention(ctx, "account-a", videoB, now)
	if err != nil {
		t.Fatalf("initialize video B retention: %v", err)
	}

	order, err := store.CreateStorageOrder(ctx, "account-a", videoA.ID, 345678901, now)
	if err != nil {
		t.Fatalf("create storage renewal: %v", err)
	}
	if _, err := store.CreateStorageOrder(ctx, "account-a", videoA.ID, 345678902, now); !errors.Is(err, ErrStorageCheckoutPending) {
		t.Fatalf("duplicate storage checkout error = %v, want ErrStorageCheckoutPending", err)
	}
	if _, _, err := store.ApplyVerifiedPayment(ctx, order.OrderCode, order.Amount, now); err != nil {
		t.Fatalf("settle storage renewal: %v", err)
	}
	extendedA, _, err := store.EnsureVideoRetention(ctx, "account-a", videoA, now)
	if err != nil {
		t.Fatalf("read renewed video retention: %v", err)
	}
	unchangedB, _, err := store.EnsureVideoRetention(ctx, "account-a", videoB, now)
	if err != nil {
		t.Fatalf("read other video retention: %v", err)
	}
	if want := expiryA.Add(StorageExtensionDays * 24 * time.Hour); !extendedA.Equal(want) {
		t.Fatalf("video A expiry = %v, want %v", extendedA, want)
	}
	if !unchangedB.Equal(expiryB) {
		t.Fatalf("video B expiry changed to %v, want %v", unchangedB, expiryB)
	}
}

func TestExpiredVideoIsUnavailableAndMarkedDeleted(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	now := time.Now().Truncate(time.Second)
	video := model.OutputVideo{
		ID:        "video-expired",
		Filename:  "video-expired.mp4",
		CreatedAt: now.Add(-16 * 24 * time.Hour),
		ExpiresAt: now.Add(-time.Hour),
	}
	if _, _, err := store.EnsureVideoRetention(ctx, "account-a", video, now); err != nil {
		t.Fatalf("initialize expired video retention: %v", err)
	}
	available, err := store.IsFileAvailable(ctx, "account-a", video.Filename, now)
	if err != nil {
		t.Fatalf("check expired video availability: %v", err)
	}
	if available {
		t.Fatal("expired video is still available")
	}
	expired, err := store.ExpiredVideos(ctx, now)
	if err != nil {
		t.Fatalf("list expired videos: %v", err)
	}
	if len(expired) != 1 || expired[0].VideoID != video.ID {
		t.Fatalf("expired videos = %+v, want only %q", expired, video.ID)
	}
	if err := store.MarkVideoDeleted(ctx, "account-a", video.ID); err != nil {
		t.Fatalf("mark expired video deleted: %v", err)
	}
	_, deleted, err := store.EnsureVideoRetention(ctx, "account-a", video, now)
	if err != nil {
		t.Fatalf("read deleted video retention: %v", err)
	}
	if !deleted {
		t.Fatal("video retention is not marked deleted")
	}
	_, err = store.CreateStorageOrder(ctx, "account-a", video.ID, 456789012, now)
	if !errors.Is(err, ErrStorageVideoGone) {
		t.Fatalf("create renewal for deleted video error = %v, want ErrStorageVideoGone", err)
	}
}
