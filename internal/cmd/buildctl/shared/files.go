/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package shared

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/httpclient"
	"github.com/goplus/spx/v4/internal/runtimebundle"
)

// ZipLimits controls bounded verification and extraction of untrusted ZIPs.
type ZipLimits = runtimebundle.Limits

// ZipExtractOptions controls bounded extraction of an untrusted ZIP.
type ZipExtractOptions struct {
	Limits ZipLimits
	// MaterializeSymlinksAsFiles writes vetted symlink targets as regular files.
	MaterializeSymlinksAsFiles bool
}

// HTTPStatusError reports a failed HTTP download response.
type HTTPStatusError struct {
	URL        string
	StatusCode int
	Status     string
}

type writerFunc func([]byte) (int, error)

func ExtractZip(srcZip, dstDir string) error {
	return ExtractZipWithOptions(srcZip, dstDir, ZipExtractOptions{})
}

func ExtractZipWithOptions(srcZip, dstDir string, options ZipExtractOptions) error {
	_, err := runtimebundle.ExtractZip(srcZip, dstDir, runtimebundle.VerifyOptions{
		Limits:                     options.Limits,
		MaterializeSymlinksAsFiles: options.MaterializeSymlinksAsFiles,
	})
	return err
}

func FetchURLToFile(url, dst string) error {
	return FetchURLToFileWithLimit(url, dst, runtimebundle.MaxArchiveBytes)
}

// FetchURLToFileWithLimit downloads atomically within maxBytes.
func FetchURLToFileWithLimit(url, dst string, maxBytes int64) error {
	return DownloadURL(url, dst, maxBytes, nil)
}

// DownloadURL publishes a bounded response only after its body closes cleanly.
func DownloadURL(url, dst string, maxBytes int64, progress func(int64, int64)) error {
	resp, err := openDownload(context.Background(), url, maxBytes)
	if err != nil {
		return err
	}
	closeBody := sync.OnceValue(resp.Body.Close)
	defer closeBody() // Staging or copying can fail before publication.
	return fileutil.WriteFileAtomic(dst, func(file *os.File) error {
		if err := copyDownload(file, resp, url, maxBytes, progress); err != nil {
			return err
		}
		return closeBody()
	}, nil)
}

// DownloadTo streams a bounded response to a caller-managed destination.
// Progress receives the number of bytes written and the declared length.
func DownloadTo(ctx context.Context, url string, dst io.Writer, maxBytes int64, progress func(int64, int64)) (err error) {
	resp, err := openDownload(ctx, url, maxBytes)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := resp.Body.Close(); err == nil {
			err = closeErr
		}
	}()
	return copyDownload(dst, resp, url, maxBytes, progress)
}

func openDownload(ctx context.Context, url string, maxBytes int64) (*http.Response, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("invalid download size limit %d", maxBytes)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpclient.Do(&http.Client{Timeout: 30 * time.Minute}, request)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, &HTTPStatusError{URL: url, StatusCode: resp.StatusCode, Status: resp.Status}
	}
	if resp.ContentLength > maxBytes {
		resp.Body.Close()
		return nil, fmt.Errorf("%w: download %s declares %d bytes, limit %d", runtimebundle.ErrArchiveLimit, url, resp.ContentLength, maxBytes)
	}
	return resp, nil
}

func copyDownload(dst io.Writer, resp *http.Response, url string, maxBytes int64, progress func(int64, int64)) error {
	output := dst
	if progress != nil && resp.ContentLength > 0 {
		var downloaded int64
		output = writerFunc(func(p []byte) (int, error) {
			n, writeErr := dst.Write(p)
			downloaded += int64(n)
			if n > 0 && downloaded <= maxBytes {
				progress(downloaded, resp.ContentLength)
			}
			return n, writeErr
		})
	}
	downloaded, err := io.Copy(output, io.LimitReader(resp.Body, downloadLimitWithOverflow(maxBytes)))
	if downloaded > maxBytes {
		return fmt.Errorf("%w: download %s exceeds limit %d", runtimebundle.ErrArchiveLimit, url, maxBytes)
	}
	if err != nil {
		return err
	}
	if resp.ContentLength > 0 && downloaded != resp.ContentLength {
		return fmt.Errorf("download %s ended after %d bytes, want %d: %w", url, downloaded, resp.ContentLength, io.ErrUnexpectedEOF)
	}
	return nil
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("download %s failed: %s", e.URL, e.Status)
}

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func downloadLimitWithOverflow(maxBytes int64) int64 {
	if maxBytes == math.MaxInt64 {
		return maxBytes
	}
	return maxBytes + 1
}
