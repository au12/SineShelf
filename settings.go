package main

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Prefs struct {
	TidyNames  bool `json:"tidyNames"`
	NeverTouch bool `json:"neverTouch"`
	Analyze    bool `json:"analyze"`
	ListenGB   int  `json:"listenGB"`

	Open   bool      `json:"-"`
	Pass   []byte    `json:"-"`
	Salt   []byte    `json:"-"`
	Secret []byte    `json:"-"`
	TOTP   []byte    `json:"-"` // the key for two-step sign-in, if it is on
	Debug  time.Time `json:"-"` // on until then
}
type stored struct {
	Prefs
	Open               bool
	Pass, Salt, Secret []byte
	Debug              time.Time
	TwoStep            []byte `json:",omitempty"`
}

type tries struct {
	fails int
	until time.Time
}

type Settings struct {
	mu   sync.RWMutex
	p    Prefs
	file string

	tries map[string]*tries // by where they come from; "" counts everyone, "code" those who had the password right
	step  int64             // the last code used, so it can't be used twice
}

func loadSettings(data string) (*Settings, error) {
	s := &Settings{file: filepath.Join(data, "settings.json"), p: Prefs{TidyNames: true, Analyze: true, ListenGB: 5}}
	if b, err := os.ReadFile(s.file); err == nil {
		st := stored{Prefs: s.p}
		if err := json.Unmarshal(b, &st); err != nil {
			return nil, err
		}
		s.p = st.Prefs
		s.p.Open, s.p.Pass, s.p.Salt, s.p.Secret, s.p.Debug, s.p.TOTP = st.Open, st.Pass, st.Salt, st.Secret, st.Debug, st.TwoStep
	}
	if len(s.p.Secret) == 0 {
		s.p.Secret = make([]byte, 32)
		rand.Read(s.p.Secret)
		return s, s.write()
	}
	return s, nil
}
func (s *Settings) get() Prefs { s.mu.RLock(); defer s.mu.RUnlock(); return s.p }
func (s *Settings) change(fn func(*Prefs)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.p)
	return s.write()
}
func (s *Settings) write() error {
	p := s.p
	b, _ := json.MarshalIndent(stored{p, p.Open, p.Pass, p.Salt, p.Secret, p.Debug, p.TOTP}, "", "  ")
	if err := os.WriteFile(s.file+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(s.file+".tmp", s.file)
}
func (s *Settings) isNew() bool { p := s.get(); return !p.Open && p.Pass == nil }

func derive(pass string, salt []byte) []byte {
	k, _ := pbkdf2.Key(sha256.New, pass, salt, 600_000, 32)
	return k
}
func (s *Settings) setPassword(pass string) error {
	salt, secret := make([]byte, 16), make([]byte, 32)
	rand.Read(salt)
	rand.Read(secret) // signs every other device out
	k := derive(pass, salt)
	return s.change(func(p *Prefs) { p.Pass, p.Salt, p.Secret, p.Open = k, salt, secret, false })
}

// visitor is where a request comes from, as far as the nearest proxy can tell.
func visitor(r *http.Request) string {
	xs := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if ip := strings.TrimSpace(xs[len(xs)-1]); ip != "" {
		return ip
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

// try checks a password. Wrong ones cost a visitor more and more waiting. A looser limit covers everyone together,
// so a stranger can't lock the owner out quickly, or guess forever by changing addresses.
func (s *Settings) try(pass, code, who string) (ok, needCode bool, wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tries == nil || len(s.tries) > 10_000 {
		s.tries = map[string]*tries{}
	}
	for _, k := range []string{who, "", "code"} {
		if s.tries[k] == nil {
			s.tries[k] = &tries{}
		}
		if w := time.Until(s.tries[k].until); w > 0 && k != "code" {
			return false, false, w
		}
	}
	if s.p.Pass != nil && len(pass) <= 1000 && hmac.Equal(derive(pass, s.p.Salt), s.p.Pass) {
		if s.p.TOTP == nil {
			clear(s.tries)
			return true, false, 0
		}
		if w := time.Until(s.tries["code"].until); w > 0 {
			return false, true, w
		}
		if code == "" {
			return false, true, 0
		}
		if n := matches(s.p.TOTP, code, time.Now()); n > s.step {
			s.step = n
			clear(s.tries)
			return true, false, 0
		}
		needCode = true
		if t := s.tries["code"]; true {
			if t.fails++; t.fails >= 5 {
				t.until = time.Now().Add(min(15*time.Minute, time.Duration(1<<min(t.fails-5, 10))*10*time.Second))
			}
		}
	}
	if t := s.tries[who]; true {
		if t.fails++; t.fails >= 5 {
			t.until = time.Now().Add(min(15*time.Minute, time.Duration(1<<min(t.fails-5, 10))*10*time.Second))
		}
	}
	if t := s.tries[""]; true {
		if t.fails++; t.fails >= 100 {
			t.until = time.Now().Add(5 * time.Second)
		}
	}
	return false, needCode, 0
}

// totp is the six-digit code an authenticator app shows during one half-minute (RFC 6238).
func totp(key []byte, step int64) string {
	m := hmac.New(sha1.New, key)
	binary.Write(m, binary.BigEndian, step)
	h := m.Sum(nil)
	o := h[len(h)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(h[o:])&0x7fffffff)%1_000_000)
}

// matches returns the half-minute a code belongs to, allowing for a clock that is a little off, or 0.
func matches(key []byte, code string, t time.Time) int64 {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	for d := int64(-1); d <= 1; d++ {
		if n := t.Unix()/30 + d; hmac.Equal([]byte(totp(key, n)), []byte(code)) {
			return n
		}
	}
	return 0
}

const cookieName = "sineshelf"

func (s *Settings) token() string {
	exp := strconv.FormatInt(time.Now().Add(180*24*time.Hour).Unix(), 10)
	return exp + "." + s.sign(exp)
}
func (s *Settings) sign(v string) string {
	m := hmac.New(sha256.New, s.get().Secret)
	m.Write([]byte(v))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
func (s *Settings) signedIn(r *http.Request) bool {
	if s.get().Open {
		return true
	}
	c, err := r.Cookie(cookieName)
	if err != nil || s.isNew() {
		return false
	}
	exp, sig, _ := strings.Cut(c.Value, ".")
	t, _ := strconv.ParseInt(exp, 10, 64)
	return hmac.Equal([]byte(sig), []byte(s.sign(exp))) && time.Now().Unix() < t
}

// fromOutside spots a visitor a proxy passed on from the internet.
func fromOutside(r *http.Request) bool {
	h := r.Header.Get("X-Forwarded-For") + "," + r.Header.Get("X-Real-Ip") + "," + r.Header.Get("Cf-Connecting-Ip")
	for a := range strings.SplitSeq(h, ",") {
		ip, err := netip.ParseAddr(strings.TrimSpace(a))
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)) {
			return true
		}
	}
	return false
}
