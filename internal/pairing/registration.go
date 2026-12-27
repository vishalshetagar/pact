package pairing

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/bytemare/opaque"
	"github.com/zalando/go-keyring"

	"github.com/vishalshetagar/pact/internal/project"
	"github.com/vishalshetagar/pact/internal/storage"
)

const Vault = "pact.workstation"

var ErrAuth = errors.New("workstation authentication failed")

// Only the registration record is stored in SQLite. Keep the OPAQUE server
// material and TLS private keys in the OS credential store.
type Registration struct {
	ID, Record []byte
	KeyName    string
}

type Enrollment struct {
	Registration
	Material []byte
}

func Register(name string, password []byte) (Enrollment, error) {
	var auth Enrollment
	conf := opaque.DefaultConfiguration()
	s, err := conf.Server()
	if err != nil {
		return auth, err
	}
	secret, pub := conf.KeyGen()
	km := &opaque.ServerKeyMaterial{Identity: []byte(name), PrivateKey: secret, PublicKeyBytes: pub.Encode(), OPRFGlobalSeed: conf.GenerateOPRFSeed()}
	if err = s.SetKeyMaterial(km); err != nil {
		return auth, err
	}
	c, err := conf.Client()
	if err != nil {
		return auth, err
	}
	req, err := c.RegistrationInit(password)
	if err != nil {
		return auth, err
	}
	auth.ID = opaque.RandomBytes(64)
	resp, err := s.RegistrationResponse(req, auth.ID, nil)
	if err != nil {
		return auth, err
	}
	record, _, err := c.RegistrationFinalize(resp, []byte("member"), []byte(name))
	if err != nil {
		return auth, err
	}
	auth.Record = record.Serialize()
	auth.Material = km.Encode()
	auth.KeyName = "enrollment-" + project.NewID()
	return auth, nil
}

func LoadEnrollment(s *storage.Store, name string, pw []byte) (*Enrollment, error) {
	var a Enrollment
	if pw != nil {
		fresh, e := Register(name, pw)
		if e != nil {
			return nil, e
		}
		if e = keyring.Set(Vault, fresh.KeyName, base64.StdEncoding.EncodeToString(fresh.Material)); e != nil {
			return nil, fmt.Errorf("OS credential storage required: %w", e)
		}
		if e = s.Put("registration", fresh.Registration); e != nil {
			return nil, e
		}
		return &fresh, nil
	}
	if e := s.Get("registration", &a.Registration); e != nil {
		return nil, e
	}
	key, e := keyring.Get(Vault, a.KeyName)
	if e != nil {
		return nil, fmt.Errorf("cannot retrieve enrollment secret: %w", e)
	}
	a.Material, e = base64.StdEncoding.DecodeString(key)
	return &a, e
}

// Bind the password exchange to the exact TLS peers. TLS proves possession of
// each private key. Discovery data alone has no authority to enroll a member.
func Binding(host, device []byte) *opaque.Configuration {
	cfg := opaque.DefaultConfiguration()
	cfg.Context, _ = json.Marshal([]any{"pact.enroll.v2", sha256.Sum256(host), sha256.Sum256(device)})
	return cfg
}
