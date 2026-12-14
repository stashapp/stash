package session

import "net"

type SessionConfig interface {
	GetUsername() string
	GetAPIKey() string

	GetSessionStoreKey() []byte
	GetMaxSessionAge() int
	ValidateCredentials(username string, password string) bool

	GetForwardAuthEnabled() bool
	GetForwardAuthHeader() string
	GetForwardAuthProxyIPRequired() bool
	GetForwardAuthProxyIP() net.IP
}
