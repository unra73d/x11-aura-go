package key

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"

	"github.com/google/go-tpm/tpm2"
	"github.com/google/go-tpm/tpm2/transport"
	"github.com/google/go-tpm/tpm2/transport/linuxtpm"
)

// chip makes keys that only the TPM of this computer can use. A handle is the key, encrypted by the TPM. It is made
// for one site and does not work for another.
type chip interface {
	make(site []byte) (handle, x, y []byte, err error)
	has(site, handle []byte) bool
	sign(site, handle, digest []byte) ([]byte, error)
}

const tpmPath = "/dev/tpmrm0"

type tpm struct{}

var errHandle = errors.New("this key is not from here")

// with opens the resource-managed TPM, which serializes contexts itself. If a long-lived TPM session
// or more than one HID channel ever appears, give it one owner worker instead of a mutex around Open.
func (t *tpm) with(f func(transport.TPM) error) error {
	c, err := linuxtpm.Open(tpmPath)
	if err != nil {
		return err
	}
	defer c.Close()
	return f(c)
}

var (
	noPassword = tpm2.PasswordAuth(nil)
	ecdsa256   = tpm2.TPMTECCScheme{Scheme: tpm2.TPMAlgECDSA,
		Details: tpm2.NewTPMUAsymScheme(tpm2.TPMAlgECDSA, &tpm2.TPMSSigSchemeECDSA{HashAlg: tpm2.TPMAlgSHA256})}
)

// parent is the key that encrypts the one for a site. The TPM always makes the same one from the seed and the site.
func parent(c transport.TPM, seed, site []byte) (tpm2.AuthHandle, func(), error) {
	point, err := hkdf.Key(sha256.New, seed, nil, "aura-key"+string(site), 64)
	if err != nil {
		return tpm2.AuthHandle{}, nil, err
	}
	r, err := tpm2.CreatePrimary{
		PrimaryHandle: tpm2.AuthHandle{Handle: tpm2.TPMRHOwner, Auth: noPassword},
		InPublic: tpm2.New2B(tpm2.TPMTPublic{
			Type: tpm2.TPMAlgECC, NameAlg: tpm2.TPMAlgSHA256,
			ObjectAttributes: tpm2.TPMAObject{Restricted: true, Decrypt: true, FixedTPM: true, FixedParent: true,
				SensitiveDataOrigin: true, UserWithAuth: true},
			Parameters: tpm2.NewTPMUPublicParms(tpm2.TPMAlgECC, &tpm2.TPMSECCParms{
				Symmetric: tpm2.TPMTSymDefObject{Algorithm: tpm2.TPMAlgAES,
					KeyBits: tpm2.NewTPMUSymKeyBits(tpm2.TPMAlgAES, tpm2.TPMKeyBits(128)),
					Mode:    tpm2.NewTPMUSymMode(tpm2.TPMAlgAES, tpm2.TPMAlgCFB)},
				CurveID: tpm2.TPMECCNistP256}),
			Unique: tpm2.NewTPMUPublicID(tpm2.TPMAlgECC, &tpm2.TPMSECCPoint{
				X: tpm2.TPM2BECCParameter{Buffer: point[:32]}, Y: tpm2.TPM2BECCParameter{Buffer: point[32:]}}),
		}),
	}.Execute(c)
	if err != nil {
		return tpm2.AuthHandle{}, nil, fmt.Errorf("the TPM makes no key: %w", err)
	}
	return tpm2.AuthHandle{Handle: r.ObjectHandle, Name: r.Name, Auth: noPassword},
		func() { tpm2.FlushContext{FlushHandle: r.ObjectHandle}.Execute(c) }, nil
}

func (t *tpm) make(site []byte) (handle, x, y []byte, err error) {
	seed := make([]byte, 20)
	rand.Read(seed)
	err = t.with(func(c transport.TPM) error {
		p, done, err := parent(c, seed, site)
		if err != nil {
			return err
		}
		defer done()
		r, err := tpm2.Create{ParentHandle: p, InPublic: tpm2.New2B(tpm2.TPMTPublic{
			Type: tpm2.TPMAlgECC, NameAlg: tpm2.TPMAlgSHA256,
			ObjectAttributes: tpm2.TPMAObject{FixedTPM: true, FixedParent: true, SensitiveDataOrigin: true,
				UserWithAuth: true, SignEncrypt: true},
			Parameters: tpm2.NewTPMUPublicParms(tpm2.TPMAlgECC, &tpm2.TPMSECCParms{Scheme: ecdsa256, CurveID: tpm2.TPMECCNistP256}),
			Unique:     tpm2.NewTPMUPublicID(tpm2.TPMAlgECC, &tpm2.TPMSECCPoint{}),
		})}.Execute(c)
		if err != nil {
			return err
		}
		public, err := r.OutPublic.Contents()
		if err != nil {
			return err
		}
		point, err := public.Unique.ECC()
		if err != nil {
			return err
		}
		x, y = pad(point.X.Buffer), pad(point.Y.Buffer)
		handle = pack(seed, r.OutPrivate.Buffer, r.OutPublic.Bytes())
		return nil
	})
	return handle, x, y, err
}

// load runs f with the key of a handle.
func (t *tpm) load(site, handle []byte, f func(transport.TPM, tpm2.AuthHandle) error) error {
	part, ok := unpack(handle, 3)
	if !ok {
		return errHandle // of another device, so the TPM is not asked
	}
	return t.with(func(c transport.TPM) error {
		p, done, err := parent(c, part[0], site)
		if err != nil {
			return err
		}
		defer done()
		r, err := tpm2.Load{ParentHandle: p, InPrivate: tpm2.TPM2BPrivate{Buffer: part[1]},
			InPublic: tpm2.BytesAs2B[tpm2.TPMTPublic](part[2])}.Execute(c)
		if err != nil {
			return fmt.Errorf("%w: %w", errHandle, err)
		}
		defer tpm2.FlushContext{FlushHandle: r.ObjectHandle}.Execute(c)
		return f(c, tpm2.AuthHandle{Handle: r.ObjectHandle, Name: r.Name, Auth: noPassword})
	})
}

func (t *tpm) has(site, handle []byte) bool {
	return t.load(site, handle, func(transport.TPM, tpm2.AuthHandle) error { return nil }) == nil
}

func (t *tpm) sign(site, handle, digest []byte) (sig []byte, err error) {
	err = t.load(site, handle, func(c transport.TPM, k tpm2.AuthHandle) error {
		r, err := tpm2.Sign{KeyHandle: k, Digest: tpm2.TPM2BDigest{Buffer: digest},
			InScheme: tpm2.TPMTSigScheme{Scheme: tpm2.TPMAlgECDSA,
				Details: tpm2.NewTPMUSigScheme(tpm2.TPMAlgECDSA, &tpm2.TPMSSchemeHash{HashAlg: tpm2.TPMAlgSHA256})},
			Validation: tpm2.TPMTTKHashCheck{Tag: tpm2.TPMSTHashCheck, Hierarchy: tpm2.TPMRHNull},
		}.Execute(c)
		if err != nil {
			return err
		}
		s, err := r.Signature.Signature.ECDSA()
		if err != nil {
			return err
		}
		sig, err = asn1.Marshal(struct{ R, S *big.Int }{
			new(big.Int).SetBytes(s.SignatureR.Buffer), new(big.Int).SetBytes(s.SignatureS.Buffer)})
		return err
	})
	return sig, err
}

// pad makes a coordinate 32 bytes long.
func pad(b []byte) []byte { return new(big.Int).SetBytes(b).FillBytes(make([]byte, 32)) }

const mark = "aura1" // begins our handles

func pack(parts ...[]byte) []byte {
	b := []byte(mark)
	for _, p := range parts {
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(p))), p...)
	}
	return b
}

func unpack(b []byte, n int) (parts [][]byte, ok bool) {
	if len(b) < len(mark) || string(b[:len(mark)]) != mark {
		return nil, false
	}
	b = b[len(mark):]
	for range n {
		if len(b) < 2 {
			return nil, false
		}
		size := int(binary.BigEndian.Uint16(b))
		if b = b[2:]; len(b) < size {
			return nil, false
		}
		parts, b = append(parts, b[:size]), b[size:]
	}
	return parts, len(b) == 0
}
