package account

import (
	"errors"
	"os"
	"strings"
)

var ErrNoCredential = errors.New("no stored credential")

var ErrNoCredentialStore = errors.New("no OS credential store is available on this platform")

type Credential struct {
	Token           string
	Username        string
	fromEnvironment bool
}

// SessionAccess belongs to the account service. Callers that pin tokens
// for a sequence of requests still have to check ownership before committing.
type SessionAccess struct {
	Token    func() (string, error)
	Rejected SessionRejector
}

//wails:ignore
func (s *Service) SessionAccess() SessionAccess {
	return SessionAccess{Token: s.SessionToken, Rejected: s.rejectSession}
}

type CredentialStore interface {
	Load() (Credential, error)
	Save(cred Credential) error
	Delete() error
}

type envCredentialStore struct {
	inner CredentialStore
}

//nolint:staticcheck // SA4023: на платформах без системного хранилища (credential_other.go) конструктор всегда возвращает ошибку, поэтому проверка err «всегда истинна»; под windows и devmock та же ветка берётся по-настоящему, и убирать её нельзя
func NewCredentialStore() (CredentialStore, error) {
	inner, err := openCredentialStore(accountCredentialKey, newSystemCredentialStore)
	if err != nil {
		return nil, err
	}
	return envCredentialStore{inner: inner}, nil
}

// NewNamedCredentialStore opens a store under its own name, separate from the
// account token. Unlike NewCredentialStore it is not overridden by
// TYPHON_API_TOKEN: that variable names the account token and nothing else.
func NewNamedCredentialStore(name string) (CredentialStore, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("credential store name is empty")
	}
	return openCredentialStore(namedCredentialKeyPrefix+name, func() (CredentialStore, error) {
		return newNamedCredentialStore(name)
	})
}

func (s envCredentialStore) Load() (Credential, error) {
	if token := os.Getenv("TYPHON_API_TOKEN"); token != "" {
		return Credential{Token: token, fromEnvironment: true}, nil
	}
	return s.inner.Load()
}

func (s envCredentialStore) Save(cred Credential) error {
	return s.inner.Save(cred)
}

func (s envCredentialStore) Delete() error {
	return s.inner.Delete()
}
