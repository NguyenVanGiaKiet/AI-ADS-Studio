package auth

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegisterCreatesHashedAccountAndAuthenticatedSession(t *testing.T) {
	store, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("create auth store: %v", err)
	}
	defer store.Close()

	request := httptest.NewRequest(http.MethodPost, "/api/auth/register", bytes.NewBufferString(
		`{"displayName":"Lan Nguyen","email":"LAN@example.com","password":"correct-horse-42"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	store.Register(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
	}
	cookie := response.Result().Cookies()[0]
	if cookie.Name != sessionCookieName || !cookie.HttpOnly || cookie.Value == "" {
		t.Fatalf("registration session cookie = %#v", cookie)
	}

	var payload struct {
		Data User `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}
	if payload.Data.Email != "lan@example.com" ||
		payload.Data.DisplayName != "Lan Nguyen" ||
		payload.Data.BrandName != "Lan Nguyen" ||
		payload.Data.NotificationEmail != "lan@example.com" ||
		len(payload.Data.ID) != 32 {
		t.Fatalf("registration user = %#v", payload.Data)
	}

	var passwordHash string
	if err := store.db.QueryRow("SELECT password_hash FROM users WHERE id = ?", payload.Data.ID).Scan(&passwordHash); err != nil {
		t.Fatalf("read stored password hash: %v", err)
	}
	if strings.Contains(passwordHash, "correct-horse-42") {
		t.Fatal("password was stored without hashing")
	}

	authRequest := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	authRequest.AddCookie(cookie)
	user, err := store.Authenticate(authRequest)
	if err != nil {
		t.Fatalf("authenticate registered user: %v", err)
	}
	if user.ID != payload.Data.ID {
		t.Fatalf("authenticated user ID = %q, want %q", user.ID, payload.Data.ID)
	}
}

func TestUpdateProfilePersistsBrandAndNotificationEmail(t *testing.T) {
	store, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("create auth store: %v", err)
	}
	defer store.Close()

	registerRequest := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(
		`{"displayName":"Lan","email":"lan@example.com","password":"correct-horse-42"}`,
	))
	registerResponse := httptest.NewRecorder()
	store.Register(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d", registerResponse.Code, http.StatusCreated)
	}
	var registered struct {
		Data User `json:"data"`
	}
	if err := json.Unmarshal(registerResponse.Body.Bytes(), &registered); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}

	request := httptest.NewRequest(http.MethodPut, "/api/auth/profile", strings.NewReader(
		`{"displayName":"Lan Nguyen","brandName":"Tiệm Nhà Lan","notificationEmail":"notice@example.com"}`,
	))
	request = request.WithContext(WithUser(request.Context(), registered.Data))
	response := httptest.NewRecorder()
	store.UpdateProfile(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("update profile status = %d: %s", response.Code, response.Body.String())
	}
	var updated struct {
		Data User `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode profile response: %v", err)
	}
	if updated.Data.DisplayName != "Lan Nguyen" ||
		updated.Data.BrandName != "Tiệm Nhà Lan" ||
		updated.Data.NotificationEmail != "notice@example.com" {
		t.Fatalf("updated profile = %+v", updated.Data)
	}
}

func TestProfileMigrationBackfillsExistingAccounts(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "legacy.sqlite")
	legacyDB, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	if _, err := legacyDB.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL UNIQUE COLLATE NOCASE,
			display_name TEXT NOT NULL,
			password_hash BLOB NOT NULL,
			created_at INTEGER NOT NULL
		)
	`); err != nil {
		t.Fatalf("create legacy account schema: %v", err)
	}
	if _, err := legacyDB.Exec(`
		INSERT INTO users (id, email, display_name, password_hash, created_at)
		VALUES ('legacy-user', 'legacy@example.com', 'Legacy Shop', X'00', 1)
	`); err != nil {
		t.Fatalf("insert legacy account: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := NewStore(databasePath)
	if err != nil {
		t.Fatalf("migrate legacy account schema: %v", err)
	}
	defer store.Close()
	var brandName, notificationEmail string
	if err := store.db.QueryRow(
		"SELECT brand_name, notification_email FROM users WHERE id = 'legacy-user'",
	).Scan(&brandName, &notificationEmail); err != nil {
		t.Fatalf("read migrated account profile: %v", err)
	}
	if brandName != "Legacy Shop" || notificationEmail != "legacy@example.com" {
		t.Fatalf("migrated profile = (%q, %q)", brandName, notificationEmail)
	}
}

func TestLoginIsCaseInsensitiveAndDuplicateRegistrationIsRejected(t *testing.T) {
	store, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("create auth store: %v", err)
	}
	defer store.Close()

	registerRequest := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(
		`{"displayName":"Lan","email":"lan@example.com","password":"correct-horse-42"}`,
	))
	registerResponse := httptest.NewRecorder()
	store.Register(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d", registerResponse.Code, http.StatusCreated)
	}

	duplicateRequest := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(
		`{"displayName":"Other","email":"LAN@example.com","password":"another-password"}`,
	))
	duplicateResponse := httptest.NewRecorder()
	store.Register(duplicateResponse, duplicateRequest)
	if duplicateResponse.Code != http.StatusConflict {
		t.Fatalf("duplicate registration status = %d, want %d", duplicateResponse.Code, http.StatusConflict)
	}

	loginRequest := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(
		`{"email":"LAN@example.com","password":"correct-horse-42"}`,
	))
	loginResponse := httptest.NewRecorder()
	store.Login(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d, want %d: %s", loginResponse.Code, http.StatusOK, loginResponse.Body.String())
	}
	if len(loginResponse.Result().Cookies()) != 1 {
		t.Fatal("successful login did not issue a session cookie")
	}
}

func TestSessionsPersistInSQLiteAndLogoutRevokesSession(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "accounts.sqlite")
	store, err := NewStore(databasePath)
	if err != nil {
		t.Fatalf("create persistent auth store: %v", err)
	}

	registerRequest := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(
		`{"displayName":"Lan","email":"lan@example.com","password":"correct-horse-42"}`,
	))
	registerResponse := httptest.NewRecorder()
	store.Register(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d", registerResponse.Code, http.StatusCreated)
	}
	sessionCookie := registerResponse.Result().Cookies()[0]
	if err := store.Close(); err != nil {
		t.Fatalf("close account store: %v", err)
	}

	reopened, err := NewStore(databasePath)
	if err != nil {
		t.Fatalf("reopen persistent auth store: %v", err)
	}
	defer reopened.Close()
	authRequest := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	authRequest.AddCookie(sessionCookie)
	if _, err := reopened.Authenticate(authRequest); err != nil {
		t.Fatalf("authenticate persisted session: %v", err)
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutRequest.AddCookie(sessionCookie)
	logoutResponse := httptest.NewRecorder()
	reopened.Logout(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want %d", logoutResponse.Code, http.StatusNoContent)
	}
	if _, err := reopened.Authenticate(authRequest); err == nil {
		t.Fatal("logged-out session still authenticates")
	}
}

func TestLoginRejectsInvalidCredentialsWithoutRevealingAccountExistence(t *testing.T) {
	store, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("create auth store: %v", err)
	}
	defer store.Close()

	registerRequest := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(
		`{"displayName":"Lan","email":"lan@example.com","password":"correct-horse-42"}`,
	))
	registerResponse := httptest.NewRecorder()
	store.Register(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want %d", registerResponse.Code, http.StatusCreated)
	}

	var messages []string
	for _, body := range []string{
		`{"email":"missing@example.com","password":"wrong-password"}`,
		`{"email":"lan@example.com","password":"wrong-password"}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body))
		response := httptest.NewRecorder()
		store.Login(response, request)
		if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "Email hoặc mật khẩu không chính xác.") {
			t.Fatalf("invalid login response = %d %q", response.Code, response.Body.String())
		}
		messages = append(messages, response.Body.String())
	}
	if messages[0] != messages[1] {
		t.Fatalf("login responses reveal account existence: %q != %q", messages[0], messages[1])
	}
}
