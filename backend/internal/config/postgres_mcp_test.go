package config

import (
	"encoding/base64"
	"testing"
)

func TestLoadPostgresMCPEncryptionKey(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
		wantNil bool
	}{
		{name: "unset", wantNil: true},
		{name: "valid key", value: base64.StdEncoding.EncodeToString(make([]byte, 32))},
		{name: "invalid base64", value: "not-base64", wantErr: true},
		{name: "wrong key length", value: base64.StdEncoding.EncodeToString(make([]byte, 16)), wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("POSTGRES_MCP_ENCRYPTION_KEY", test.value)
			key, err := loadPostgresMCPEncryptionKey()
			if (err != nil) != test.wantErr {
				t.Fatalf("loadPostgresMCPEncryptionKey() error = %v, wantErr %t", err, test.wantErr)
			}
			if test.wantNil && key != nil {
				t.Fatal("expected an unset key")
			}
			if !test.wantNil && !test.wantErr && len(key) != 32 {
				t.Fatalf("key length = %d, want 32", len(key))
			}
		})
	}
}
