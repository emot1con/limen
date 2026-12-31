package cloudinary

import (
	"context"
	"fmt"
	"io"
	"os"

	cloudinarysdk "github.com/cloudinary/cloudinary-go/v2"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
)

const maxImageBytes int64 = 10 << 20

type Asset struct {
	URL      string
	PublicID string
	Format   string
	Bytes    int
	Width    int
	Height   int
}

type Uploader interface {
	UploadImage(ctx context.Context, reader io.Reader, size int64, contentType string) (Asset, error)
}

type Client struct {
	upload func(context.Context, interface{}, uploader.UploadParams) (*uploader.UploadResult, error)
}

func NewFromEnv() (*Client, error) {
	raw := os.Getenv("CLOUDINARY_URL")
	if raw == "" {
		return nil, fmt.Errorf("CLOUDINARY_URL is required")
	}
	sdk, err := cloudinarysdk.NewFromURL(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid CLOUDINARY_URL: %w", err)
	}
	return NewClient(sdk.Upload.Upload), nil
}

func NewClient(upload func(context.Context, interface{}, uploader.UploadParams) (*uploader.UploadResult, error)) *Client {
	return &Client{upload: upload}
}

func (c *Client) UploadImage(ctx context.Context, reader io.Reader, size int64, contentType string) (Asset, error) {
	if size <= 0 || size > maxImageBytes {
		return Asset{}, fmt.Errorf("image exceeds size limit")
	}
	if !allowedImageType(contentType) {
		return Asset{}, fmt.Errorf("unsupported image type")
	}
	if c.upload == nil {
		return Asset{}, fmt.Errorf("cloudinary uploader is unavailable")
	}
	result, err := c.upload(ctx, reader, uploader.UploadParams{ResourceType: "image"})
	if err != nil {
		return Asset{}, err
	}
	if result.Error.Message != "" {
		return Asset{}, fmt.Errorf("%s", result.Error.Message)
	}
	if result.SecureURL == "" {
		return Asset{}, fmt.Errorf("cloudinary upload missing secure url")
	}
	return Asset{
		URL:      result.SecureURL,
		PublicID: result.PublicID,
		Format:   result.Format,
		Bytes:    result.Bytes,
		Width:    result.Width,
		Height:   result.Height,
	}, nil
}

func allowedImageType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}
