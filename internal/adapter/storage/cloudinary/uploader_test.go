package cloudinary

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cloudinary/cloudinary-go/v2/api"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
)

func TestNewFromEnv(t *testing.T) {
	t.Setenv("CLOUDINARY_URL", "")
	if _, err := NewFromEnv(); err == nil {
		t.Fatal("expected missing URL error")
	}
	t.Setenv("CLOUDINARY_URL", "cloudinary://key:secret@example")
	if _, err := NewFromEnv(); err != nil {
		t.Fatalf("expected valid Cloudinary URL, got %v", err)
	}
}

func TestUploadImageValidation(t *testing.T) {
	client := NewClient(nil)
	cases := []struct {
		name string
		size int64
		mime string
	}{
		{name: "empty", size: 0, mime: "image/png"},
		{name: "too large", size: maxImageBytes + 1, mime: "image/png"},
		{name: "bad mime", size: 1, mime: "text/plain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := client.UploadImage(context.Background(), strings.NewReader("x"), tc.size, tc.mime); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestUploadImageResultAndErrors(t *testing.T) {
	client := NewClient(func(_ context.Context, _ interface{}, params uploader.UploadParams) (*uploader.UploadResult, error) {
		if params.ResourceType != "image" {
			t.Fatalf("resource type %q", params.ResourceType)
		}
		return &uploader.UploadResult{SecureURL: "https://cdn.example/a.png", PublicID: "a", Format: "png", Bytes: 3, Width: 10, Height: 20}, nil
	})
	asset, err := client.UploadImage(context.Background(), strings.NewReader("png"), 3, "image/png")
	if err != nil || asset.URL != "https://cdn.example/a.png" || asset.PublicID != "a" || asset.Format != "png" || asset.Bytes != 3 || asset.Width != 10 || asset.Height != 20 {
		t.Fatalf("asset %#v err %v", asset, err)
	}

	client = NewClient(func(context.Context, interface{}, uploader.UploadParams) (*uploader.UploadResult, error) {
		return nil, errors.New("upload failed")
	})
	if _, err := client.UploadImage(context.Background(), strings.NewReader("png"), 3, "image/png"); err == nil {
		t.Fatal("expected upload error")
	}

	client = NewClient(func(context.Context, interface{}, uploader.UploadParams) (*uploader.UploadResult, error) {
		return &uploader.UploadResult{Error: api.ErrorResp{Message: "cloudinary failed"}}, nil
	})
	if _, err := client.UploadImage(context.Background(), strings.NewReader("png"), 3, "image/png"); err == nil {
		t.Fatal("expected Cloudinary response error")
	}

	client = NewClient(func(context.Context, interface{}, uploader.UploadParams) (*uploader.UploadResult, error) {
		return &uploader.UploadResult{}, nil
	})
	if _, err := client.UploadImage(context.Background(), strings.NewReader("png"), 3, "image/png"); err == nil {
		t.Fatal("expected missing URL error")
	}

	client = NewClient(nil)
	if _, err := client.UploadImage(context.Background(), strings.NewReader("png"), 3, "image/png"); err == nil {
		t.Fatal("expected unavailable uploader error")
	}
}

func TestAllowedImageType(t *testing.T) {
	for _, mime := range []string{"image/jpeg", "image/png", "image/webp", "image/gif"} {
		if !allowedImageType(mime) {
			t.Errorf("%s rejected", mime)
		}
	}
	if allowedImageType("text/plain") {
		t.Fatal("text/plain accepted")
	}
}
