package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const version = "36.2"

type releaseAsset struct {
	platform string
	sha256   string
}

var assets = map[string]releaseAsset{
	"windows/amd64": {"win64", "f0c128dc0d8492eceece83bb459a4c0e316764b929ffbf1aa416357fd644edd3"},
	"linux/amd64":   {"linux-x86_64", "121f6c7afe1d4d0e3ea6aab9432038599250134cbf4474cb1167d2c7decd4278"},
	"linux/arm64":   {"linux-aarch_64", "8b8f18bd2b30346efbc698dd5a73dd7c805f3ef8380f6dfc95c768f3f1852f6a"},
	"darwin/amd64":  {"osx-x86_64", "228cc7add4616cc14ca5e80dee83209d44449a7aee95a914ae748fa374efb078"},
	"darwin/arm64":  {"osx-aarch_64", "9cd98a532c5c5e0c4161314de0225de27e4c8a323917b6ea7b1b714d3ae23466"},
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != version {
		log.Fatalf("expected install-protoc version %s", version)
	}
	if err := install(); err != nil {
		log.Fatal(err)
	}
}

func install() error {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	asset, ok := assets[platform]
	if !ok {
		return fmt.Errorf("no install-protoc %s archive configured for %s", version, platform)
	}
	dir := filepath.Join("bin", "install-protoc-"+version)
	executable := "install-protoc"
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", executable)); err == nil {
		if _, err := os.Stat(filepath.Join(dir, "include", "google", "protobuf", "timestamp.proto")); err == nil {
			return nil
		}
	}

	archive, err := download(asset)
	if err != nil {
		return err
	}
	if err := os.MkdirAll("bin", 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp("bin", "install-protoc-download-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := os.CopyFS(staging, archive); err != nil {
		return fmt.Errorf("extract install-protoc archive: %w", err)
	}
	if err := os.Rename(staging, dir); err != nil {
		return fmt.Errorf("install install-protoc into %s (remove that directory if it contains an incomplete installation): %w", dir, err)
	}
	return nil
}

func download(asset releaseAsset) (*zip.Reader, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	url := fmt.Sprintf("https://github.com/protocolbuffers/protobuf/releases/download/v%s/protoc-%s-%s.zip", version, version, asset.platform)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download install-protoc: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download install-protoc: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != asset.sha256 {
		return nil, fmt.Errorf("install-protoc archive checksum mismatch")
	}
	return zip.NewReader(bytes.NewReader(data), int64(len(data)))
}
