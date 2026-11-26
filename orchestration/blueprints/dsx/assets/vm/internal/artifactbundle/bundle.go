// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package artifactbundle transports immutable tool and runtime directories over OCI.
package artifactbundle

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
)

const schema = "vm.directory/registry/v1"
const maxArchive = int64(8 << 30)

type Client struct {
	Config    artifactcache.Config
	Keychain  authn.Keychain
	Transport http.RoundTripper
}

func (c Client) options(ctx context.Context) []remote.Option {
	k := c.Keychain
	if k == nil {
		k = authn.DefaultKeychain
	}
	opts := []remote.Option{remote.WithContext(ctx), remote.WithAuthFromKeychain(k), remote.WithJobs(1)}
	if c.Transport != nil {
		opts = append(opts, remote.WithTransport(c.Transport))
	}
	return opts
}

func registryError(ref name.Reference, err error) error {
	code := diagnostic.CodeUnavailable
	var response *transport.Error
	if errors.As(err, &response) {
		switch response.StatusCode {
		case http.StatusNotFound:
			code = diagnostic.CodeNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			code = diagnostic.CodePermission
		}
	}
	return &diagnostic.Error{Code: code, Summary: "artifact registry operation failed", Fields: []diagnostic.Field{{Label: "reference", Value: ref.Name()}}, Cause: err, CauseSensitive: true}
}

func absent(ref name.Reference, err error) bool {
	var response *transport.Error
	return errors.As(err, &response) && response.StatusCode == http.StatusNotFound && response.Request != nil && response.Request.Method == http.MethodGet && response.Request.URL != nil && response.Request.URL.Path == "/v2/"+ref.Context().RepositoryStr()+"/manifests/"+ref.Identifier()
}

// Restore leaves destination untouched on misses and errors. Only verified
// directories are atomically installed; an existing nonempty directory is rejected.
func (c Client) Restore(ctx context.Context, kind, key, destination string) (bool, error) {
	if err := c.Config.Validate(); err != nil {
		return false, err
	}
	if !c.Config.Enabled() {
		return false, nil
	}
	ref, err := c.Config.Reference(kind, key)
	if err != nil {
		return false, err
	}
	desc, err := remote.Get(ref, c.options(ctx)...)
	if absent(ref, err) {
		return false, nil
	}
	if err != nil {
		return false, registryError(ref, err)
	}
	img, err := remote.Image(ref.Context().Digest(desc.Digest.String()), c.options(ctx)...)
	if err != nil {
		return false, registryError(ref, err)
	}
	config, err := validate(img, kind, key)
	if err != nil {
		return false, err
	}
	layers, err := img.Layers()
	if err != nil {
		return false, err
	}
	stream, err := layers[0].Uncompressed()
	if err != nil {
		return false, err
	}
	defer stream.Close()
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return false, err
	}
	stage, err := os.MkdirTemp(parent, ".vm-artifact-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(stage)
	digest := sha256.New()
	limited := &io.LimitedReader{R: stream, N: maxArchive + 1}
	reader := io.TeeReader(limited, digest)
	if err := unpack(ctx, reader, stage); err != nil {
		return false, err
	}
	// Read the trailer too, so the archive digest covers every byte.
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return false, err
	}
	if limited.N == 0 {
		return false, fmt.Errorf("artifact archive exceeds size limit")
	}
	if hex.EncodeToString(digest.Sum(nil)) != config.Config.Labels["io.vm.archive.sha256"] {
		return false, fmt.Errorf("artifact archive digest does not match its manifest")
	}
	if info, err := os.Lstat(destination); err == nil {
		if !info.IsDir() {
			return false, fmt.Errorf("artifact destination is not an empty directory")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	// Bundles contain shared immutable tools, never private runtime state.
	// MkdirTemp's 0700 root must not make restored QEMU inaccessible to VM owners.
	if err := os.Chmod(stage, 0755); err != nil {
		return false, err
	}
	// os.Rename rejects existing directories before calling rename(2). The
	// syscall atomically replaces an empty directory, rejects files/symlinks,
	// and fails if another writer populated the destination during restore.
	// Do not remove destination first: failures must preserve the caller's path.
	for {
		err = syscall.Rename(stage, destination)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		return false, &os.LinkError{Op: "rename", Old: stage, New: destination, Err: err}
	}
	return true, nil
}

func validate(img v1.Image, kind, key string) (*v1.ConfigFile, error) {
	rawManifest, err := img.RawManifest()
	if err != nil {
		return nil, err
	}
	expected, err := img.Digest()
	if err != nil {
		return nil, err
	}
	manifestHash := sha256.Sum256(rawManifest)
	if len(rawManifest) > 65536 || expected.String() != fmt.Sprintf("sha256:%x", manifestHash) {
		return nil, fmt.Errorf("artifact manifest digest or size is invalid")
	}
	var m v1.Manifest
	if err := json.Unmarshal(rawManifest, &m); err != nil {
		return nil, err
	}
	if m.SchemaVersion != 2 || m.MediaType != types.OCIManifestSchema1 || len(m.Layers) != 1 || m.Config.MediaType != types.OCIConfigJSON || len(m.Config.URLs) != 0 || m.Config.Size > 65536 || m.Config.Size < 1 || m.Layers[0].Size < 1 || m.Layers[0].Size > maxArchive || m.Layers[0].MediaType != types.OCILayer || len(m.Layers[0].URLs) != 0 {
		return nil, fmt.Errorf("artifact manifest has an unsupported format")
	}
	rawConfig, err := img.RawConfigFile()
	if err != nil {
		return nil, err
	}
	configHash := sha256.Sum256(rawConfig)
	if int64(len(rawConfig)) != m.Config.Size || m.Config.Digest.String() != fmt.Sprintf("sha256:%x", configHash) {
		return nil, fmt.Errorf("artifact config digest or size is invalid")
	}
	var cfg v1.ConfigFile
	if err := json.Unmarshal(rawConfig, &cfg); err != nil {
		return nil, err
	}
	l := cfg.Config.Labels
	if l["io.vm.artifact.schema"] != schema || l["io.vm.artifact.kind"] != kind || l["io.vm.artifact.inputs"] != strings.TrimPrefix(key, "sha256:") || cfg.OS != runtime.GOOS || cfg.Architecture != runtime.GOARCH {
		return nil, fmt.Errorf("artifact inputs or platform do not match the requested build")
	}
	if raw, err := hex.DecodeString(l["io.vm.archive.sha256"]); err != nil || len(raw) != 32 {
		return nil, fmt.Errorf("artifact archive digest is invalid")
	}
	if cfg.RootFS.Type != "layers" || len(cfg.RootFS.DiffIDs) != 1 || cfg.RootFS.DiffIDs[0].String() != "sha256:"+l["io.vm.archive.sha256"] {
		return nil, fmt.Errorf("artifact archive digest does not match its layer identity")
	}
	return &cfg, nil
}

// Push refuses to replace different bytes at an existing input-derived tag.
func (c Client) Push(ctx context.Context, kind, key, directory string) error {
	if err := c.Config.Validate(); err != nil {
		return err
	}
	if !c.Config.Enabled() || !c.Config.Publish {
		return nil
	}
	ref, err := c.Config.Reference(kind, key)
	if err != nil {
		return err
	}
	archive, err := os.CreateTemp("", "vm-artifact-*.tar")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	digest := sha256.New()
	err = pack(ctx, directory, io.MultiWriter(archive, digest))
	closeErr := archive.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	layer, err := tarball.LayerFromFile(archive.Name(), tarball.WithMediaType(types.OCILayer))
	if err != nil {
		return err
	}
	img, err := mutate.AppendLayers(empty.Image, layer)
	if err != nil {
		return err
	}
	cfg := &v1.ConfigFile{Architecture: runtime.GOARCH, OS: runtime.GOOS, Config: v1.Config{Labels: map[string]string{
		"io.vm.artifact.schema": schema, "io.vm.artifact.kind": kind, "io.vm.artifact.inputs": strings.TrimPrefix(key, "sha256:"), "io.vm.archive.sha256": hex.EncodeToString(digest.Sum(nil)),
	}}}
	diffID, err := layer.DiffID()
	if err != nil {
		return err
	}
	cfg.RootFS = v1.RootFS{Type: "layers", DiffIDs: []v1.Hash{diffID}}
	img, err = mutate.ConfigFile(img, cfg)
	if err != nil {
		return err
	}
	img = mutate.MediaType(mutate.ConfigMediaType(img, types.OCIConfigJSON), types.OCIManifestSchema1)
	existing, err := remote.Get(ref, c.options(ctx)...)
	if err == nil {
		want, err := img.Digest()
		if err != nil {
			return err
		}
		if existing.Digest != want {
			return &diagnostic.Error{Code: diagnostic.CodeConflict, Summary: "artifact input tag already contains different content", Fields: []diagnostic.Field{{Label: "reference", Value: ref.Name()}}}
		}
		return c.verifyExisting(ctx, ref, existing.Digest, kind, key)
	}
	if !absent(ref, err) {
		return registryError(ref, err)
	}
	if err := remote.Write(ref, img, c.options(ctx)...); err != nil {
		return registryError(ref, err)
	}
	return nil
}

// A matching manifest whose config or layer disappeared is corrupt, not an
// already-published artifact. Verify its referenced content before reusing it.
func (c Client) verifyExisting(ctx context.Context, ref name.Reference, digest v1.Hash, kind, key string) error {
	img, err := remote.Image(ref.Context().Digest(digest.String()), c.options(ctx)...)
	if err != nil {
		return registryError(ref, err)
	}
	if _, err := validate(img, kind, key); err != nil {
		return err
	}
	manifest, err := img.Manifest()
	if err != nil {
		return err
	}
	layers, err := img.Layers()
	if err != nil {
		return err
	}
	stream, err := layers[0].Compressed()
	if err != nil {
		return registryError(ref, err)
	}
	hash := sha256.New()
	size, readErr := io.Copy(hash, io.LimitReader(stream, maxArchive+1))
	if err := errors.Join(readErr, stream.Close()); err != nil {
		return registryError(ref, err)
	}
	if size != manifest.Layers[0].Size || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != manifest.Layers[0].Digest.String() {
		return fmt.Errorf("existing artifact layer digest or size is invalid")
	}
	return nil
}

func validLink(name, target string) bool {
	if path.IsAbs(target) || strings.Contains(target, "\\") {
		return false
	}
	resolved := path.Clean(path.Join(path.Dir(name), target))
	return fs.ValidPath(resolved) && resolved != "."
}

func pack(ctx context.Context, directory string, writer io.Writer) (returnErr error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	w := tar.NewWriter(&boundedWriter{writer: writer, remaining: maxArchive})
	defer func() { returnErr = errors.Join(returnErr, w.Close()) }()
	var total int64
	var entries int
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		entries++
		if entries > 100000 {
			return fmt.Errorf("artifact directory has too many entries")
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		h := &tar.Header{Name: name, Mode: int64(info.Mode().Perm()), Format: tar.FormatPAX}
		switch {
		case entry.IsDir():
			h.Typeflag = tar.TypeDir
		case info.Mode().IsRegular():
			h.Typeflag = tar.TypeReg
			h.Size = info.Size()
			total += h.Size
		case info.Mode()&os.ModeSymlink != 0:
			target, err := root.Readlink(name)
			if err != nil {
				return err
			}
			if !validLink(name, target) {
				return fmt.Errorf("artifact symlink escapes its directory: %s", name)
			}
			h.Typeflag = tar.TypeSymlink
			h.Linkname = target
		default:
			return fmt.Errorf("artifact contains a special file: %s", name)
		}
		if total > maxArchive {
			return fmt.Errorf("artifact directory exceeds size limit")
		}
		if err := w.WriteHeader(h); err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return nil
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		_, copyErr := io.CopyN(w, f, h.Size)
		return errors.Join(copyErr, f.Close())
	})
}

func unpack(ctx context.Context, reader io.Reader, directory string) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	r := tar.NewReader(reader)
	seen := map[string]bool{}
	var total int64
	type directoryMode struct {
		name string
		mode os.FileMode
	}
	var modes []directoryMode
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := r.Next()
		if err == io.EOF {
			for index := len(modes) - 1; index >= 0; index-- {
				if err := root.Chmod(modes[index].name, modes[index].mode); err != nil {
					return err
				}
			}
			return nil
		}
		if err != nil {
			return err
		}
		n := strings.TrimSuffix(h.Name, "/")
		if !fs.ValidPath(n) || n == "." || strings.Contains(n, "\\") || seen[n] {
			return fmt.Errorf("artifact archive contains an invalid or duplicate path")
		}
		seen[n] = true
		if len(seen) > 100000 {
			return fmt.Errorf("artifact archive has too many entries")
		}
		total += h.Size
		if h.Size < 0 || total > maxArchive {
			return fmt.Errorf("artifact archive exceeds size limit")
		}
		if err := root.MkdirAll(path.Dir(n), 0755); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(n, 0755); err != nil {
				return err
			}
			modes = append(modes, directoryMode{n, os.FileMode(h.Mode) & 0777})
		case tar.TypeReg:
			f, err := root.OpenFile(n, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode)&0777)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyN(f, r, h.Size)
			if err := errors.Join(copyErr, f.Chmod(os.FileMode(h.Mode)&0777), f.Close()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if !validLink(n, h.Linkname) {
				return fmt.Errorf("artifact symlink escapes its directory")
			}
			if err := root.Symlink(h.Linkname, n); err != nil {
				return err
			}
		default:
			return fmt.Errorf("artifact archive contains an unsupported entry")
		}
	}
}

type boundedWriter struct {
	writer    io.Writer
	remaining int64
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, fmt.Errorf("artifact archive exceeds size limit")
	}
	n, err := w.writer.Write(p)
	w.remaining -= int64(n)
	return n, err
}
