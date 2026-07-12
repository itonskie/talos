package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"time"

	tokenpb "github.com/digital-dream-labs/api/go/tokenpb"
	"github.com/golang-jwt/jwt/v5"
)

// Fixed identity values for Milestone 1. The primary-user handshake doesn't do
// a real per-robot ESN lookup (it happens before the robot is associated), so
// wire-pod uses these defaults and the robot accepts them.
const (
	defaultESN = "00601b50"  // robot serial; requestor_id becomes "vic:" + this
	tokenUser  = "wirepod"   // user_id; any non-empty string works
	tokenType  = "user+robot"

	// The robot never verifies the signature, so the RSA key is a throwaway
	// generated fresh per call. 1024 bits is plenty for something nobody checks.
	signingKeyBits = 1024
)

// tokenTTL is how long a minted token claims to be valid. Also pins the "time"
// import so the claims-building code below can use time.Now() freely.
const tokenTTL = 30 * 24 * time.Hour

// tokenServer implements tokenpb.TokenServer. Embedding UnimplementedTokenServer
// gives every RPC we haven't written yet a default "unimplemented" response, so
// the struct satisfies the full interface while we only fill in the ones we need.
type tokenServer struct {
	tokenpb.UnimplementedTokenServer
}

func newTokenServer() *tokenServer {
	return &tokenServer{}
}

// AssociatePrimaryUser is the one RPC Milestone 1 needs: it makes the robot
// consider itself owned by a user and hands back the tokens it stores for later
// calls. We return a well-formed JWT (see mintToken) plus a random client token.
func (s *tokenServer) AssociatePrimaryUser(ctx context.Context, req *tokenpb.AssociatePrimaryUserRequest) (*tokenpb.AssociatePrimaryUserResponse, error) {
	log.Printf("token: AssociatePrimaryUser from client=%q (esn=%s)", req.GetClientName(), defaultESN)

	jwtStr, err := mintToken(defaultESN)
	if err != nil {
		return nil, fmt.Errorf("mint token: %w", err)
	}

	return &tokenpb.AssociatePrimaryUserResponse{
		Data: &tokenpb.TokenBundle{
			Token:       jwtStr,       // the JWT the robot parses for its identity
			ClientToken: newClientToken(), // opaque session token the robot stores
		},
	}, nil
}

// mintToken builds and signs the JWT the robot reads for its identity. The
// signature is throwaway (the robot never checks it); what has to be exactly
// right is the set of claims.
func mintToken(esn string) (string, error) {
	key, err := rsa.GenerateKey(rand.Reader, signingKeyBits)
	if err != nil {
		return "", fmt.Errorf("generate throwaway signing key: %w", err)
	}

	// TODO(human): build the claims map the robot's parser requires.
	//
	// Replace this empty map. The robot reads six claims and rejects the token
	// if any is missing or the wrong type — the test in token_test.go encodes
	// the exact contract. See the Learn-by-Doing note for the full spec.
	claims := jwt.MapClaims{
		"token_id": randomHex(16),
		"token_type": tokenType,
		"user_id": tokenUser,
		"requestor_id": "vic:" + esn,
		"iat": time.Now().Format(time.RFC3339),
		"expires": time.Now().Add(tokenTTL),
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS512, claims).SignedString(key)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// newClientToken returns the opaque "client token" the robot stores alongside
// its JWT and presents on later calls. wire-pod uses 16 random bytes,
// base64-encoded; the value is never parsed, only compared, so any unique
// random string works.
func newClientToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand is the OS CSPRNG; a failure means the machine is broken.
		panic(fmt.Sprintf("talos: crypto/rand failed: %v", err))
	}
	return base64.StdEncoding.EncodeToString(b)
}

// randomHex returns n random bytes as a lowercase hex string — handy for the
// token_id claim (a unique, opaque identifier).
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("talos: crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b)
}
