// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/nvidia/dante/src/vm/internal/commandlog"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/identifier"
	"github.com/nvidia/dante/src/vm/internal/imageartifact"
)

var imageBuildArgumentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type BuildRequest struct {
	Tag       string
	Directory string
	Parent    string
	Arguments map[string]string
	NoCache   bool
}

func (s ImageService) Build(ctx context.Context, request BuildRequest) (_ domain.Image, returnErr error) {
	if err := s.ArtifactCache.Validate(); err != nil {
		return domain.Image{}, err
	}
	if s.Store == nil {
		return domain.Image{}, invalidOperation("image store is unavailable")
	}
	secrets := make([]string, 0, len(request.Arguments))
	for _, value := range request.Arguments {
		secrets = append(secrets, value)
	}
	ctx, bundle := commandlog.BeginFailureBundle(ctx, filepath.Join(s.Store.Dir(), "failures", "image-build"), "image build", secrets)
	defer func() { returnErr = bundle.Finish(returnErr) }()
	if s.Builder == nil {
		return domain.Image{}, invalidOperation("image builder is unavailable")
	}
	if request.Tag == "" {
		return domain.Image{}, invalidOperation("image build tag is empty")
	}
	if request.Directory == "" {
		return domain.Image{}, invalidOperation("image build directory is empty")
	}
	if err := ValidateBuildArguments(request.Arguments); err != nil {
		return domain.Image{}, err
	}
	if s.newIdentifier == nil || s.now == nil || s.ensureIdentity == nil {
		return domain.Image{}, invalidOperation("image build dependencies are unavailable")
	}
	parentReference := request.Parent
	parentDeclaredByRecipe := false
	var recipe domain.ImageRecipe
	variables := inheritedBuildArguments(ctx, request.Arguments)
	if inspector, ok := s.Builder.(RecipeInspector); ok {
		commandlog.SetFailurePhase(ctx, "inspect recipe")
		inspected, err := inspector.Inspect(ctx, request.Directory, variables)
		if err != nil {
			return domain.Image{}, err
		}
		recipe = inspected
		variables = recipeBuildArguments(variables, request.Arguments, recipe.DeclaredVariables)
		if recipe.Parent != "" && request.Parent != "" {
			return domain.Image{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "image parent is declared twice", Fields: []diagnostic.Field{{Label: "recipe parent", Value: recipe.Parent}, {Label: "command-line parent", Value: request.Parent}}, Hint: "remove '--from' or remove local.vm_from from Image.pkr.hcl"}
		}
		if recipe.Parent != "" {
			parentReference = recipe.Parent
			parentDeclaredByRecipe = true
		}
	}
	var parent *domain.Image
	commandlog.SetFailurePhase(ctx, "resolve parent")
	if parentReference != "" {
		resolved, err := s.Store.ResolveImage(ctx, parentReference)
		if err != nil {
			if parentDeclaredByRecipe && errors.Is(err, identifier.ErrNotFound) {
				return domain.Image{}, &diagnostic.Error{Code: diagnostic.CodeNotFound, Summary: "image recipe parent is unavailable", Fields: []diagnostic.Field{{Label: "child image", Value: request.Tag}, {Label: "parent image", Value: parentReference}}, Hint: "build or pull the parent into this local image catalog, then retry", Cause: err}
			}
			return domain.Image{}, err
		}
		if !resolved.Managed {
			hint := "import or rebuild the parent image before using '--from'"
			if parentDeclaredByRecipe {
				hint = "import or rebuild the parent image before using it as a recipe layer"
			}
			return domain.Image{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "layered image parent must be managed by vm", Fields: []diagnostic.Field{{Label: "parent image", Value: parentReference}, {Label: "artifact", Value: resolved.DiskPath}}, Hint: hint}
		}
		if resolved.IdentityVersion < imageartifact.LegacyIdentityVersion {
			hint := "rebuild the parent image before using '--from'"
			if parentDeclaredByRecipe {
				hint = "rebuild the parent image before using it as a recipe layer"
			}
			return domain.Image{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "layered image parent uses a legacy local identity", Fields: []diagnostic.Field{{Label: "parent image", Value: parentReference}, {Label: "identity version", Value: fmt.Sprint(resolved.IdentityVersion)}}, Hint: hint}
		}
		chain, err := s.Store.ResolveImageChain(ctx, resolved)
		if err != nil {
			return domain.Image{}, err
		}
		if err := verifyImageChain(ctx, s.Store, chain); err != nil {
			return domain.Image{}, err
		}
		parent = &resolved
	}
	commandlog.SetFailurePhase(ctx, "prepare SSH identity")
	sshIdentity, err := s.ensureIdentity(ctx, filepath.Join(s.Store.Dir(), "ssh"))
	if err != nil {
		return domain.Image{}, err
	}
	variables["vm_ssh_authorized_key"] = strings.TrimSpace(sshIdentity.PublicKey)
	variables["vm_ssh_private_key_file"] = sshIdentity.PrivateKeyPath
	commandlog.SetFailurePhase(ctx, "calculate build inputs")
	buildMetadata, err := s.calculateBuildInputs(ctx, request.Directory, variables, recipe, parent)
	if err != nil {
		return domain.Image{}, &diagnostic.Error{
			Code: diagnostic.CodeUnavailable, Summary: "image build inputs could not be calculated",
			Fields: []diagnostic.Field{{Label: "build directory", Value: request.Directory}}, Cause: err,
		}
	}
	var registryReference name.Tag
	remoteEnabled := s.ArtifactCache.Enabled() && recipe.SSHIdentity == "instance"
	if remoteEnabled {
		if s.RegistryCache == nil {
			return domain.Image{}, invalidOperation("image registry cache is unavailable")
		}
		registryReference, err = s.ArtifactCache.Reference("images", buildMetadata.Hash)
		if err != nil {
			return domain.Image{}, err
		}
	}
	publish := func(image domain.Image) (domain.Image, error) {
		if remoteEnabled && s.ArtifactCache.Publish {
			commandlog.SetFailurePhase(ctx, "publish image build cache")
			if err := s.RegistryCache.Publish(ctx, registryReference, image); err != nil {
				return domain.Image{}, err
			}
		}
		return image, nil
	}
	commandlog.SetFailurePhase(ctx, "check build cache")
	if !request.NoCache {
		cached, resolveErr := s.Store.ResolveImage(ctx, request.Tag)
		if resolveErr == nil && cached.Managed && cached.BuildInput != nil && cached.BuildInput.Hash == buildMetadata.Hash {
			chain, chainErr := s.Store.ResolveImageChain(ctx, cached)
			if chainErr != nil {
				return domain.Image{}, chainErr
			}
			if err := verifyImageChain(ctx, s.Store, chain); err != nil {
				return domain.Image{}, err
			}
			return publish(cached)
		}
		if resolveErr != nil && !errors.Is(resolveErr, identifier.ErrNotFound) {
			return domain.Image{}, resolveErr
		}
		if remoteEnabled {
			commandlog.SetFailurePhase(ctx, "restore image build cache")
			if err := s.Store.CheckImageBuild(ctx, request.Tag); err != nil {
				return domain.Image{}, err
			}
			restored, hit, err := s.RegistryCache.Restore(ctx, registryReference, buildMetadata, request.Tag)
			if err != nil {
				return domain.Image{}, err
			}
			if hit {
				if restored.BuildInput == nil || restored.BuildInput.Hash != buildMetadata.Hash {
					return domain.Image{}, fmt.Errorf("restored image build inputs do not match requested inputs")
				}
				return restored, nil
			}
		}
	}
	commandlog.SetFailurePhase(ctx, "prepare build")
	if err := s.Store.CheckImageBuild(ctx, request.Tag); err != nil {
		return domain.Image{}, err
	}
	id, err := s.newIdentifier()
	if err != nil {
		return domain.Image{}, err
	}
	createdAt := s.now().UTC()
	// Revalidate immediately before the first filesystem or builder effect. The
	// store repeats this guard transactionally when publication reaches SQLite.
	if err := s.Store.CheckImageBuild(ctx, request.Tag); err != nil {
		return domain.Image{}, err
	}
	commandlog.SetFailurePhase(ctx, "build image")
	image, err := s.Builder.Build(ctx, request.Directory, variables, parent, recipe)
	if err != nil {
		return domain.Image{}, err
	}
	commandlog.SetFailurePhase(ctx, "validate built image")
	if parent == nil && image.ParentHash != "" {
		return domain.Image{}, &diagnostic.Error{Code: diagnostic.CodeCorrupt, Summary: "image builder returned an unexpected parent reference", Fields: []diagnostic.Field{{Label: "parent hash", Value: image.ParentHash}}}
	}
	if parent != nil && image.ParentHash != parent.Hash {
		return domain.Image{}, &diagnostic.Error{Code: diagnostic.CodeCorrupt, Summary: "image builder returned the wrong parent reference", Fields: []diagnostic.Field{{Label: "selected parent", Value: parent.Hash}, {Label: "built parent", Value: image.ParentHash}}}
	}
	if parent != nil && image.CPUModel == "" {
		image.CPUModel = parent.CPUModel
	}
	commandlog.SetFailurePhase(ctx, "revalidate build inputs")
	finalMetadata, err := s.calculateBuildInputs(ctx, request.Directory, variables, recipe, parent)
	if err != nil {
		return domain.Image{}, &diagnostic.Error{
			Code: diagnostic.CodeUnavailable, Summary: "image build inputs could not be revalidated",
			Fields: []diagnostic.Field{{Label: "build directory", Value: request.Directory}}, Cause: err,
		}
	}
	if finalMetadata.Hash != buildMetadata.Hash {
		return domain.Image{}, &diagnostic.Error{
			Code: diagnostic.CodeConflict, Summary: "image build inputs changed while the image was building",
			Fields: []diagnostic.Field{{Label: "build directory", Value: request.Directory}},
			Hint:   "stabilize the recipe and source inputs, then retry the build",
		}
	}
	image.ID, image.Tag, image.CreatedAt = id, request.Tag, createdAt
	image.BuildInput = &buildMetadata
	commandlog.SetFailurePhase(ctx, "publish image")
	if err := ctx.Err(); err != nil {
		return domain.Image{}, err
	}
	published, err := s.Store.PublishImage(ctx, image)
	if err != nil {
		return domain.Image{}, err
	}
	return publish(published)
}

func parentOutputHash(parent *domain.Image) string {
	if parent == nil {
		return ""
	}
	return parent.Hash
}

// ValidateBuildArguments validates user-provided Packer variable names.
func ValidateBuildArguments(arguments map[string]string) error {
	names := make([]string, 0, len(arguments))
	for name := range arguments {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !imageBuildArgumentName.MatchString(name) {
			return &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "image build argument name is invalid", Fields: []diagnostic.Field{{Label: "argument", Value: name}}, Hint: "use a Packer variable name containing ASCII letters, digits, and underscores"}
		}
		if strings.HasPrefix(name, "vm_") {
			return &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "image build argument name is reserved", Fields: []diagnostic.Field{{Label: "argument", Value: name}}, Hint: "choose a name that does not begin with 'vm_'"}
		}
	}
	return nil
}

func cloneBuildArguments(arguments map[string]string) map[string]string {
	result := make(map[string]string, len(arguments)+2)
	for name, value := range arguments {
		result[name] = value
	}
	return result
}
