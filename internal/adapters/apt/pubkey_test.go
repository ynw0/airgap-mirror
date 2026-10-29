package apt

import (
	"bytes"
	"testing"

	"golang.org/x/crypto/openpgp"
)

func TestExportArmoredPublicKeyOmitsPrivateKey(t *testing.T) {
	body, err := ExportArmoredPublicKey(writeTempPrivateKey(t))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte("PRIVATE KEY")) {
		t.Fatal("exported key contains a private key marker")
	}
	entities, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(entities) != 1 || entities[0].PrimaryKey == nil {
		t.Fatalf("public entities = %+v", entities)
	}
	if entities[0].PrivateKey != nil {
		t.Fatal("parsed public key still has a private key")
	}
}
