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

package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/runtimebundle"
)

// downloadSpec pins both cached downloads and forced refreshes to this manifest.
func (env engineDownloadEnv) downloadSpec(name string) (runtimebundle.FetchSpec, error) {
	if env.manifest == nil {
		return runtimebundle.FetchSpec{}, fmt.Errorf("cannot download %q without a runtime manifest", name)
	}
	asset, ok := env.manifest.Asset(name)
	if !ok {
		return runtimebundle.FetchSpec{}, fmt.Errorf("runtime asset %q is not present in the manifest", name)
	}
	if asset.Size > runtimebundle.MaxArchiveBytes {
		return runtimebundle.FetchSpec{}, fmt.Errorf("%w: %s size %d exceeds limit %d", runtimebundle.ErrArchiveLimit, name, asset.Size, runtimebundle.MaxArchiveBytes)
	}
	return runtimebundle.FetchSpec{
		Name: asset.CacheName(), URL: env.urlPrefix + name,
		Size: asset.Size, SHA256: asset.SHA256,
		Fetch: func(ctx context.Context, url string, dst io.Writer) error {
			return streamDownload(ctx, url, dst, asset.Size)
		},
	}, nil
}

// withCachedAsset keeps the verified file under a read lease until use returns.
func (env engineDownloadEnv) withCachedAsset(name string, use func(*runtimebundle.AcquiredFile, int64) error) (err error) {
	spec, err := env.downloadSpec(name)
	if err != nil {
		return err
	}
	file, err := runtimebundle.AcquireFile(context.Background(), env.assetCacheDir, spec)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	return use(file, spec.Size)
}

func streamDownload(ctx context.Context, url string, dst io.Writer, maxBytes int64) error {
	fmt.Fprintf(os.Stdout, "Downloading %s\n", url)
	lastReport := time.Now().Add(-time.Second)
	return shared.DownloadTo(ctx, url, dst, maxBytes, func(done, declared int64) {
		if time.Since(lastReport) >= 500*time.Millisecond || done == declared {
			end := "\r"
			if done == declared {
				end = "\n"
			}
			fmt.Fprintf(os.Stdout, "  %.1f%% (%s/%s)%s", float64(done)*100/float64(declared), formatDownloadSize(done), formatDownloadSize(declared), end)
			lastReport = time.Now()
		}
	})
}

func formatDownloadSize(size int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)

	switch {
	case size >= gb:
		return fmt.Sprintf("%.1fGB", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1fMB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.1fKB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%dB", size)
	}
}
