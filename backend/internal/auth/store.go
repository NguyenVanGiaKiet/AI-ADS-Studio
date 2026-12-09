package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

const (
	sessionCookieName = "ads_video_session"
	sessionDuration   = 30 * 24 * time.Hour
	maxAuthBodySize   = 16 << 10
)

type User struct {
	ID                string `json:"id"`
	Email             string `json:"email"`
	DisplayName       string `json:"displayName"`
	BrandName         string `json:"brandName"`
	NotificationEmail string `json:"notificationEmail"`
}

type RegistrationProvisioner func(context.Context, *sql.Tx, User) error

type Store struct {
	db                *sql.DB
	dummyPasswordHash []byte
}

type userContextKey struct{}

func NewStore(databasePath string) (*Store, error) {
	if databasePath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(databasePath), 0700); err != nil {
			return nil, fmt.Errorf("create account database directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		return nil, fmt.Errorf("open account database: %w", err)
	}
	db.SetMaxOpenConns(1)

	for _, statement := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA journal_mode = WAL",
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL UNIQUE COLLATE NOCASE,
			display_name TEXT NOT NULL,
			brand_name TEXT NOT NULL DEFAULT '',
			notification_email TEXT NOT NULL DEFAULT '',
			password_hash BLOB NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at INTEGER NOT NULL
		)`,
		"CREATE INDEX IF NOT EXISTS sessions_expires_at ON sessions(expires_at)",
	} {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("initialize account database: %w", err)
		}
	}
	for _, column := range []struct {
		name       string
		definition string
		backfill   string
	}{
		{
			name:       "brand_name",
			definition: "brand_name TEXT NOT NULL DEFAULT ''",
			backfill:   "UPDATE users SET brand_name = display_name WHERE brand_name = ''",
		},
		{
			name:       "notification_email",
			definition: "notification_email TEXT NOT NULL DEFAULT ''",
			backfill:   "UPDATE users SET notification_email = email WHERE notification_email = ''",
		},
	} {
		added, err := ensureUserColumn(db, column.name, column.definition)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("migrate account profile: %w", err)
		}
		if added {
			if _, err := db.Exec(column.backfill); err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("initialize account profile: %w", err)
			}
		}
	}

	dummyPasswordHash, err := bcrypt.GenerateFromPassword([]byte("invalid-password-placeholder"), bcrypt.DefaultCost)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize password verifier: %w", err)
	}

	if databasePath != ":memory:" {
		if err := os.Chmod(databasePath, 0600); err != nil && !os.IsNotExist(err) {
			_ = db.Close()
			return nil, fmt.Errorf("secure account database file: %w", err)
		}
	}

	return &Store{db: db, dummyPasswordHash: dummyPasswordHash}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Register(w http.ResponseWriter, r *http.Request) {
	s.RegisterWithProvisioner(w, r, nil)
}

func (s *Store) RegisterWithProvisioner(w http.ResponseWriter, r *http.Request, provision RegistrationProvisioner) {
	var request struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Password    string `json:"password"`
	}
	if !decodeAuthRequest(w, r, &request) {
		return
	}

	request.DisplayName = strings.TrimSpace(request.DisplayName)
	request.Email = strings.ToLower(strings.TrimSpace(request.Email))
	if request.DisplayName == "" || utf8.RuneCountInString(request.DisplayName) > 80 {
		writeAuthError(w, http.StatusBadRequest, "Vui lòng nhập tên hiển thị không quá 80 ký tự.")
		return
	}
	if !validEmail(request.Email) {
		writeAuthError(w, http.StatusBadRequest, "Địa chỉ email không hợp lệ.")
		return
	}
	if len(request.Password) < 8 || len(request.Password) > 72 {
		writeAuthError(w, http.StatusBadRequest, "Mật khẩu cần ít nhất 8 ký tự và không quá 72 byte.")
		return
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo tài khoản lúc này.")
		return
	}
	userID, err := newRandomID(16)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo tài khoản lúc này.")
		return
	}
	sessionToken, err := newRandomToken(32)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}

	expiresAt := time.Now().Add(sessionDuration)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo tài khoản lúc này.")
		return
	}
	result, err := tx.ExecContext(r.Context(),
		"INSERT INTO users (id, email, display_name, brand_name, notification_email, password_hash, created_at) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(email) DO NOTHING",
		userID, request.Email, request.DisplayName, request.DisplayName, request.Email, passwordHash, time.Now().Unix(),
	)
	if err != nil {
		_ = tx.Rollback()
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo tài khoản lúc này.")
		return
	}
	rowsInserted, err := result.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo tài khoản lúc này.")
		return
	}
	if rowsInserted == 0 {
		_ = tx.Rollback()
		writeAuthError(w, http.StatusConflict, "Email này đã được đăng ký.")
		return
	}
	user := User{
		ID: userID, Email: request.Email, DisplayName: request.DisplayName,
		BrandName: request.DisplayName, NotificationEmail: request.Email,
	}
	if provision != nil {
		if err := provision(r.Context(), tx, user); err != nil {
			_ = tx.Rollback()
			writeAuthError(w, http.StatusInternalServerError, "Không thể hoàn tất khởi tạo tài khoản.")
			return
		}
	}
	if err := insertSession(r.Context(), tx, sessionToken, userID, expiresAt); err != nil {
		_ = tx.Rollback()
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}
	if err := tx.Commit(); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể hoàn tất đăng ký.")
		return
	}

	setSessionCookie(w, r, sessionToken, expiresAt)
	writeAuthJSON(w, http.StatusCreated, map[string]any{
		"data": user,
	})
}

func (s *Store) Login(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeAuthRequest(w, r, &request) {
		return
	}

	request.Email = strings.ToLower(strings.TrimSpace(request.Email))
	var user User
	var passwordHash []byte
	err := s.db.QueryRowContext(r.Context(),
		"SELECT id, email, display_name, brand_name, notification_email, password_hash FROM users WHERE email = ?",
		request.Email,
	).Scan(&user.ID, &user.Email, &user.DisplayName, &user.BrandName, &user.NotificationEmail, &passwordHash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeAuthError(w, http.StatusInternalServerError, "Không thể đăng nhập lúc này.")
		return
	}
	hashToCompare := passwordHash
	if errors.Is(err, sql.ErrNoRows) {
		hashToCompare = s.dummyPasswordHash
	}
	passwordErr := bcrypt.CompareHashAndPassword(hashToCompare, []byte(request.Password))
	if errors.Is(err, sql.ErrNoRows) || passwordErr != nil {
		writeAuthError(w, http.StatusUnauthorized, "Email hoặc mật khẩu không chính xác.")
		return
	}

	sessionToken, err := newRandomToken(32)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}
	expiresAt := time.Now().Add(sessionDuration)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM sessions WHERE expires_at <= ?", time.Now().Unix()); err != nil {
		_ = tx.Rollback()
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}
	if err := insertSession(r.Context(), tx, sessionToken, user.ID, expiresAt); err != nil {
		_ = tx.Rollback()
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}
	if err := tx.Commit(); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể tạo phiên đăng nhập.")
		return
	}

	setSessionCookie(w, r, sessionToken, expiresAt)
	writeAuthJSON(w, http.StatusOK, map[string]any{"data": user})
}

func (s *Store) Me(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "Vui lòng đăng nhập.")
		return
	}
	writeAuthJSON(w, http.StatusOK, map[string]any{"data": user})
}

func (s *Store) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeAuthError(w, http.StatusUnauthorized, "Vui lòng đăng nhập.")
		return
	}
	var request struct {
		DisplayName       string `json:"displayName"`
		BrandName         string `json:"brandName"`
		NotificationEmail string `json:"notificationEmail"`
	}
	if !decodeAuthRequest(w, r, &request) {
		return
	}
	request.DisplayName = strings.TrimSpace(request.DisplayName)
	request.BrandName = strings.TrimSpace(request.BrandName)
	request.NotificationEmail = strings.ToLower(strings.TrimSpace(request.NotificationEmail))
	if request.DisplayName == "" || utf8.RuneCountInString(request.DisplayName) > 80 {
		writeAuthError(w, http.StatusBadRequest, "Tên hiển thị phải có từ 1 đến 80 ký tự.")
		return
	}
	if request.BrandName == "" || utf8.RuneCountInString(request.BrandName) > 80 {
		writeAuthError(w, http.StatusBadRequest, "Tên thương hiệu phải có từ 1 đến 80 ký tự.")
		return
	}
	if request.NotificationEmail != "" && !validEmail(request.NotificationEmail) {
		writeAuthError(w, http.StatusBadRequest, "Email nhận thông báo không hợp lệ.")
		return
	}

	result, err := s.db.ExecContext(r.Context(), `
		UPDATE users SET display_name = ?, brand_name = ?, notification_email = ?
		WHERE id = ?
	`, request.DisplayName, request.BrandName, request.NotificationEmail, user.ID)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "Không thể lưu thông tin tài khoản.")
		return
	}
	updated, err := result.RowsAffected()
	if err != nil || updated != 1 {
		writeAuthError(w, http.StatusInternalServerError, "Không thể lưu thông tin tài khoản.")
		return
	}
	user.DisplayName = request.DisplayName
	user.BrandName = request.BrandName
	user.NotificationEmail = request.NotificationEmail
	writeAuthJSON(w, http.StatusOK, map[string]any{"data": user})
}

func (s *Store) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if _, err := s.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token_hash = ?", hashToken(cookie.Value)); err != nil {
			writeAuthError(w, http.StatusInternalServerError, "Không thể đăng xuất lúc này.")
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) Authenticate(r *http.Request) (User, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return User{}, err
	}
	var user User
	err = s.db.QueryRowContext(r.Context(), `
		SELECT users.id, users.email, users.display_name, users.brand_name, users.notification_email
		FROM sessions
		JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = ? AND sessions.expires_at > ?
	`, hashToken(cookie.Value), time.Now().Unix()).Scan(
		&user.ID, &user.Email, &user.DisplayName, &user.BrandName, &user.NotificationEmail,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, http.ErrNoCookie
	}
	if err != nil {
		return User{}, fmt.Errorf("look up account session: %w", err)
	}
	return user, nil
}

func WithUser(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, userContextKey{}, user)
}

func UserFromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userContextKey{}).(User)
	return user, ok
}

func insertSession(ctx context.Context, tx *sql.Tx, token, userID string, expiresAt time.Time) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)",
		hashToken(token), userID, expiresAt.Unix(),
	)
	return err
}

func ensureUserColumn(db *sql.DB, column, definition string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(users)")
	if err != nil {
		return false, err
	}
	found := false
	for rows.Next() {
		var id, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&id, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return false, err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return false, err
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	if found {
		return false, nil
	}
	if _, err := db.Exec("ALTER TABLE users ADD COLUMN " + definition); err != nil {
		return false, err
	}
	return true, nil
}

func decodeAuthRequest(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodySize)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeAuthError(w, http.StatusBadRequest, "Dữ liệu gửi lên không hợp lệ.")
		return false
	}
	return true
}

func validEmail(value string) bool {
	if len(value) > 254 {
		return false
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && strings.Contains(value, "@")
}

func newRandomToken(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func newRandomID(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func writeAuthJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAuthError(w http.ResponseWriter, status int, message string) {
	writeAuthJSON(w, status, map[string]string{"error": message})
}
