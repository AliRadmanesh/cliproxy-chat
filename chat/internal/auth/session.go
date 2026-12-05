// Package auth implements the stateless signed session cookie.
//
// Cookie value = base64url(payload JSON) "." base64url(HMAC-SHA256(payload)).
// The payload only names *who* (admin, or user id); whether that user is still
// active is re-checked in the database on every request, so disabling a user
// takes effect immediately.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const CookieName = "cc_session"

const TTL = 30 * 24 * time.Hour

type Session struct {
	Admin  bool  `json:"a,omitempty"`
	UserID int64 `json:"u,omitempty"`
	Exp    int64 `json:"e"`
}

type Signer struct{ secret []byte }

func NewSigner(secret []byte) *Signer { return &Signer{secret: secret} }

func (s *Signer) mac(msg string) string {
	h := hmac.New(sha256.New, s.secret)
	h.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (s *Signer) Sign(sess Session) string {
	sess.Exp = time.Now().Add(TTL).Unix()
	b, _ := json.Marshal(sess)
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + s.mac(p)
}

var ErrInvalid = errors.New("invalid session")

func (s *Signer) Verify(v string) (Session, error) {
	var sess Session
	p, sig, ok := strings.Cut(v, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.mac(p))) {
		return sess, ErrInvalid
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil || json.Unmarshal(b, &sess) != nil || time.Now().Unix() > sess.Exp {
		return sess, ErrInvalid
	}
	return sess, nil
}
