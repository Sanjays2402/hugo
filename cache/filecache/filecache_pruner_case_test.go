// Copyright 2026 The Hugo Authors. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package filecache_test

import (
	"os"
	"strings"
	"testing"

	"github.com/gohugoio/hugo/cache/filecache"
	"github.com/spf13/afero"

	qt "github.com/frankban/quicktest"
)

// TestPruneCaseInsensitiveFilesystem is a regression test for #15101.
//
// On case-insensitive filesystems (macOS APFS, Windows) the on-disk path of a
// cache entry can differ in case from the lowercased cache key that the build
// used to read it, for example because the cache was created by an older Hugo
// version that preserved the source directory case. Prune must not delete such
// files: the same build just used them.
func TestPruneCaseInsensitiveFilesystem(t *testing.T) {
	t.Parallel()
	c := qt.New(t)

	configStr := `
resourceDir = "myresources"
contentDir = "content"
dataDir = "data"
i18nDir = "i18n"
layoutDir = "layouts"
assetDir = "assets"
archeTypedir = "archetypes"

[caches]
[caches.images]
maxAge = "1h"
dir = ":resourceDir/_gen"
`

	fs := afero.NewMemMapFs()
	p := newPathsSpec(t, fs, configStr)
	fileCacheConfig := p.Cfg.GetConfigSection("caches").(filecache.Configs)
	caches, err := filecache.NewCaches(fileCacheConfig, fs)
	c.Assert(err, qt.IsNil)
	caches.SetResourceFs(fs)
	cache := caches[filecache.CacheKeyImages]

	// The build uses the lowercased cache key (this is what
	// resources/images/ImageCache.getOrCreate passes to fcache.ReadOrCreate).
	const lowerKey = "mybundle/cover_hu_deadbeef.jpeg"
	_, _, err = cache.GetOrCreateBytes(lowerKey, func() ([]byte, error) {
		return []byte("image-bytes"), nil
	})
	c.Assert(err, qt.IsNil)

	// Discover the actual on-disk path Hugo wrote to; the cache's Fs is rooted.
	var writtenPath string
	afero.Walk(fs, "", func(p string, info os.FileInfo, err error) error {
		if info != nil && !info.IsDir() && strings.Contains(p, "cover_hu_deadbeef.jpeg") {
			writtenPath = p
		}
		return nil
	})
	c.Assert(writtenPath, qt.Not(qt.Equals), "")

	// Simulate an on-disk entry whose directory case does not match the key:
	// a legacy cache carried forward from a pre-v0.123 Hugo, restored by a CI
	// cache plugin, etc. On a case-insensitive filesystem the read above would
	// still hit this file; MemMapFs is case-sensitive, so we move it explicitly.
	mixedPath := strings.Replace(writtenPath, "/mybundle/", "/MyBundle/", 1)
	c.Assert(mixedPath, qt.Not(qt.Equals), writtenPath)
	c.Assert(fs.MkdirAll(strings.TrimSuffix(mixedPath, "/cover_hu_deadbeef.jpeg"), 0o755), qt.IsNil)
	data, err := afero.ReadFile(fs, writtenPath)
	c.Assert(err, qt.IsNil)
	c.Assert(afero.WriteFile(fs, mixedPath, data, 0o644), qt.IsNil)
	c.Assert(fs.Remove(writtenPath), qt.IsNil)
	c.Assert(fs.Remove(strings.TrimSuffix(writtenPath, "/cover_hu_deadbeef.jpeg")), qt.IsNil)

	// Prune. The just-used entry must survive, even though the on-disk name
	// differs in case from the key recorded by Lock().
	count, err := caches.Prune()
	c.Assert(err, qt.IsNil)
	c.Assert(count, qt.Equals, 0)

	stillThere, err := afero.Exists(fs, mixedPath)
	c.Assert(err, qt.IsNil)
	c.Assert(stillThere, qt.IsTrue)
}
