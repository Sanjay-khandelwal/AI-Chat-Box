package config

import (
	"os"
	"strings"
)

type ImageConfig struct {
	CloudflareAccountID string
	CloudflareAPIToken  string
	CloudflareModel     string
}

func loadImageConfig() ImageConfig {
	return ImageConfig{
		CloudflareAccountID: strings.TrimSpace(os.Getenv("CLOUDFLARE_ACCOUNT_ID")),
		CloudflareAPIToken:  strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN")),
		CloudflareModel:     strings.TrimSpace(os.Getenv("CLOUDFLARE_IMAGE_MODEL")),
	}
}
