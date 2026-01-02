package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"cloud.google.com/go/storage"
)

// GCSStorage represents Google Cloud Storage handler
type GCSStorage struct {
	client     *storage.Client
	bucket     string
	bucketName string
	publicURL  string
}

// NewGCSStorage creates a new GCS storage handler
func NewGCSStorage() (*GCSStorage, error) {
	ctx := context.Background()
	
	// Get bucket name from env
	bucketName := os.Getenv("GCS_BUCKET")
	if bucketName == "" {
		return nil, fmt.Errorf("GCS_BUCKET environment variable not set")
	}
	
	// Get optional custom domain (for Cloud CDN)
	publicURL := os.Getenv("GCS_PUBLIC_URL")
	if publicURL == "" {
		// Default to storage.googleapis.com
		publicURL = fmt.Sprintf("https://storage.googleapis.com/%s", bucketName)
	}
	
	// Create GCS client using default credentials (Workload Identity)
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCS client: %v", err)
	}
	
	// Test bucket access
	bucket := client.Bucket(bucketName)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	
	_, err = bucket.Attrs(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to access bucket %s: %v", bucketName, err)
	}
	
	fmt.Printf("✅ GCS Storage initialized: gs://%s\n", bucketName)
	fmt.Printf("📍 Public URL: %s\n", publicURL)
	
	return &GCSStorage{
		client:     client,
		bucket:     bucketName,
		bucketName: bucketName,
		publicURL:  publicURL,
	}, nil
}

// UploadFile uploads a file to GCS
func (s *GCSStorage) UploadFile(ctx context.Context, key string, file io.Reader, contentType string) (string, error) {
	// Create object writer
	obj := s.client.Bucket(s.bucket).Object(key)
	writer := obj.NewWriter(ctx)
	
	// Set content type
	writer.ObjectAttrs.ContentType = contentType
	
	// Set cache control (public, 1 year)
	writer.ObjectAttrs.CacheControl = "public, max-age=31536000"
	
	// Copy file content
	if _, err := io.Copy(writer, file); err != nil {
		writer.Close()
		return "", fmt.Errorf("failed to write to GCS: %v", err)
	}
	
	// Close writer (finalizes upload)
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("failed to close GCS writer: %v", err)
	}
	
	// Make object publicly readable
	acl := obj.ACL()
	if err := acl.Set(ctx, storage.AllUsers, storage.RoleReader); err != nil {
		fmt.Printf("⚠️  Warning: failed to make object public: %v\n", err)
		// Don't fail, just warn
	}
	
	// Return public URL
	publicURL := fmt.Sprintf("%s/%s", s.publicURL, key)
	
	fmt.Printf("✅ Uploaded to GCS: %s\n", publicURL)
	
	return publicURL, nil
}

// DeleteFile deletes a file from GCS
func (s *GCSStorage) DeleteFile(ctx context.Context, key string) error {
	obj := s.client.Bucket(s.bucket).Object(key)
	
	if err := obj.Delete(ctx); err != nil {
		return fmt.Errorf("failed to delete from GCS: %v", err)
	}
	
	fmt.Printf("🗑️  Deleted from GCS: %s\n", key)
	
	return nil
}

// GetSignedURL generates a signed URL for temporary access (if files are private)
func (s *GCSStorage) GetSignedURL(ctx context.Context, key string, expiration time.Duration) (string, error) {
	opts := &storage.SignedURLOptions{
		Scheme:  storage.SigningSchemeV4,
		Method:  "GET",
		Expires: time.Now().Add(expiration),
	}
	
	url, err := s.client.Bucket(s.bucket).SignedURL(key, opts)
	if err != nil {
		return "", fmt.Errorf("failed to generate signed URL: %v", err)
	}
	
	return url, nil
}

// Close closes the GCS client
func (s *GCSStorage) Close() error {
	return s.client.Close()
}
