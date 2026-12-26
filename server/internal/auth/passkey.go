package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"gorm.io/gorm"
)

type webAuthnUser struct {
	user        model.User
	credentials []webauthn.Credential
}

func (u *webAuthnUser) WebAuthnID() []byte {
	return []byte(fmt.Sprintf("pcm-user-%d", u.user.ID))
}

func (u *webAuthnUser) WebAuthnName() string {
	return u.user.Username
}

func (u *webAuthnUser) WebAuthnDisplayName() string {
	if u.user.DisplayName != "" {
		return u.user.DisplayName
	}
	return u.user.Username
}

func (u *webAuthnUser) WebAuthnCredentials() []webauthn.Credential {
	return u.credentials
}

func (u *webAuthnUser) WebAuthnIcon() string { return "" }

type passkeySessionEntry struct {
	userID    uint
	data      *webauthn.SessionData
	expiresAt time.Time
}

// PasskeyService handles WebAuthn registration and passwordless login backed by UserPasskey.
type PasskeyService struct {
	db       *gorm.DB
	wa       *webauthn.WebAuthn
	mu       sync.Mutex
	sessions map[string]passkeySessionEntry
}

func NewPasskeyService(db *gorm.DB, cfg config.AuthConfig) (*PasskeyService, error) {
	rpID := cfg.RPID
	if rpID == "" {
		rpID = "localhost"
	}
	rpOrigin := cfg.RPOrigin
	if rpOrigin == "" {
		rpOrigin = "http://localhost:5000"
	}
	displayName := cfg.RPDisplayName
	if displayName == "" {
		displayName = "PCManager"
	}

	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: displayName,
		RPID:          rpID,
		RPOrigins:     []string{rpOrigin},
	})
	if err != nil {
		return nil, fmt.Errorf("init webauthn: %w", err)
	}
	return &PasskeyService{
		db:       db,
		wa:       wa,
		sessions: make(map[string]passkeySessionEntry),
	}, nil
}

func (s *PasskeyService) loadWebAuthnUser(userID uint) (*webAuthnUser, error) {
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return nil, err
	}
	var keys []model.UserPasskey
	s.db.Where("user_id = ?", userID).Find(&keys)

	creds := make([]webauthn.Credential, 0, len(keys))
	for _, k := range keys {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(k.CredentialJSON), &c); err == nil {
			creds = append(creds, c)
		}
	}
	return &webAuthnUser{user: user, credentials: creds}, nil
}

func (s *PasskeyService) saveSession(userID uint, data *webauthn.SessionData) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v.expiresAt) {
			delete(s.sessions, k)
		}
	}
	id := RandomHex(16)
	s.sessions[id] = passkeySessionEntry{
		userID:    userID,
		data:      data,
		expiresAt: now.Add(5 * time.Minute),
	}
	return id
}

func (s *PasskeyService) popSession(id string) (*passkeySessionEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.sessions[id]
	if ok {
		delete(s.sessions, id)
	}
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return &entry, true
}

func (s *PasskeyService) BeginRegistration(userID uint) (string, *protocol.CredentialCreation, error) {
	u, err := s.loadWebAuthnUser(userID)
	if err != nil {
		return "", nil, err
	}
	creation, session, err := s.wa.BeginRegistration(u)
	if err != nil {
		return "", nil, err
	}
	return s.saveSession(userID, session), creation, nil
}

func (s *PasskeyService) FinishRegistration(userID uint, sessionID, name string, r *http.Request) (*model.UserPasskey, error) {
	entry, ok := s.popSession(sessionID)
	if !ok || entry.userID != userID {
		return nil, errors.New("passkey registration session expired or invalid")
	}
	u, err := s.loadWebAuthnUser(userID)
	if err != nil {
		return nil, err
	}
	cred, err := s.wa.FinishRegistration(u, *entry.data, r)
	if err != nil {
		return nil, err
	}
	rawJSON, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "Passkey " + time.Now().Format("2006-01-02 15:04")
	}
	pk := &model.UserPasskey{
		UserID:         userID,
		Name:           name,
		CredentialID:   base64.RawURLEncoding.EncodeToString(cred.ID),
		CredentialJSON: string(rawJSON),
		SignCount:      cred.Authenticator.SignCount,
	}
	if err := s.db.Create(pk).Error; err != nil {
		return nil, err
	}
	return pk, nil
}

func (s *PasskeyService) BeginLogin(username string) (string, *protocol.CredentialAssertion, error) {
	if username != "" {
		var user model.User
		if err := s.db.Where("username = ? AND status = 1", username).First(&user).Error; err != nil {
			return "", nil, errors.New("user not found or disabled")
		}
		u, err := s.loadWebAuthnUser(user.ID)
		if err != nil {
			return "", nil, err
		}
		if len(u.credentials) == 0 {
			return "", nil, errors.New("no passkey registered for this user")
		}
		assertion, session, err := s.wa.BeginLogin(u)
		if err != nil {
			return "", nil, err
		}
		return s.saveSession(user.ID, session), assertion, nil
	}

	assertion, session, err := s.wa.BeginDiscoverableLogin()
	if err != nil {
		return "", nil, err
	}
	return s.saveSession(0, session), assertion, nil
}

func (s *PasskeyService) FinishLogin(sessionID string, r *http.Request) (*model.User, error) {
	entry, ok := s.popSession(sessionID)
	if !ok {
		return nil, errors.New("passkey login session expired or invalid")
	}

	var matchedUser *model.User
	var cred *webauthn.Credential
	var err error

	if entry.userID > 0 {
		u, loadErr := s.loadWebAuthnUser(entry.userID)
		if loadErr != nil {
			return nil, loadErr
		}
		cred, err = s.wa.FinishLogin(u, *entry.data, r)
		if err != nil {
			return nil, err
		}
		matchedUser = &u.user
	} else {
		handler := func(rawID, userHandle []byte) (webauthn.User, error) {
			credID := base64.RawURLEncoding.EncodeToString(rawID)
			var pk model.UserPasskey
			if err := s.db.Where("credential_id = ?", credID).First(&pk).Error; err != nil {
				return nil, err
			}
			u, err := s.loadWebAuthnUser(pk.UserID)
			if err != nil {
				return nil, err
			}
			matchedUser = &u.user
			return u, nil
		}
		cred, err = s.wa.FinishDiscoverableLogin(handler, *entry.data, r)
		if err != nil {
			return nil, err
		}
	}

	if matchedUser == nil || matchedUser.Status != 1 {
		return nil, errors.New("account disabled or not found")
	}

	if cred != nil {
		credID := base64.RawURLEncoding.EncodeToString(cred.ID)
		now := time.Now().UTC()
		rawJSON, _ := json.Marshal(cred)
		s.db.Model(&model.UserPasskey{}).
			Where("credential_id = ?", credID).
			Updates(map[string]any{
				"sign_count":      cred.Authenticator.SignCount,
				"last_used_at":    now,
				"credential_json": string(rawJSON),
			})
	}
	return matchedUser, nil
}
