package config

import (
	"reflect"
	"testing"
)

func TestLoadCORSAllowedOriginsDefaultsToLocalFrontend(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "")

	origins, err := loadCORSAllowedOrigins()
	if err != nil {
		t.Fatalf("loadCORSAllowedOrigins() error = %v", err)
	}
	if !reflect.DeepEqual(origins, defaultCORSOrigins) {
		t.Errorf("origins = %#v, want %#v", origins, defaultCORSOrigins)
	}
}

func TestLoadCORSAllowedOriginsParsesConfiguredOrigins(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", " https://chat.example.com/,http://localhost:5173 ")

	origins, err := loadCORSAllowedOrigins()
	if err != nil {
		t.Fatalf("loadCORSAllowedOrigins() error = %v", err)
	}
	want := []string{"https://chat.example.com", "http://localhost:5173"}
	if !reflect.DeepEqual(origins, want) {
		t.Errorf("origins = %#v, want %#v", origins, want)
	}
}

func TestLoadCORSAllowedOriginsRejectsWildcards(t *testing.T) {
	for _, value := range []string{"*", "https://*.example.com"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("CORS_ALLOWED_ORIGINS", value)

			if _, err := loadCORSAllowedOrigins(); err == nil {
				t.Fatal("loadCORSAllowedOrigins() error = nil, want wildcard validation error")
			}
		})
	}
}
