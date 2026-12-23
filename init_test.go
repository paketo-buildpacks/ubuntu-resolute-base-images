package acceptance_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/uuid"
	"github.com/onsi/gomega/format"
	"github.com/paketo-buildpacks/occam"
	"github.com/paketo-buildpacks/packit/v2/pexec"
	"github.com/paketo-buildpacks/packit/v2/vacation"
	"github.com/sclevine/spec"
	"github.com/sclevine/spec/report"

	. "github.com/onsi/gomega"
)

var tinyImages struct {
	RunArchive string
}

var baseImages struct {
	BuildArchive string
	RunArchive   string
}

var staticImages struct {
	RunArchive string
}

var tinyImagesNoStacks struct {
	RunArchive string
}

var baseImagesNoStacks struct {
	BuildArchive string
	RunArchive   string
}

var staticImagesNoStacks struct {
	RunArchive string
}

var RegistryUrl string

type sharedResources struct {
	BaseBuildImage         string
	BaseRunImage           string
	BaseBuildImageNoStacks string
	BaseRunImageNoStacks   string
	TinyRunImage           string
	TinyRunImageNoStacks   string
	StaticRunImage         string
	StaticRunImageNoStacks string
	BaseBuilder            string
	BaseBuilderNoStacks    string
}

var shared *sharedResources

func by(_ string, f func()) { f() }

func TestAcceptance(t *testing.T) {

	format.MaxLength = 0
	SetDefaultEventuallyTimeout(30 * time.Second)

	Expect := NewWithT(t).Expect

	RegistryUrl = os.Getenv("REGISTRY_URL")
	Expect(RegistryUrl).NotTo(Equal(""))

	root, err := filepath.Abs(".")
	Expect(err).ToNot(HaveOccurred())

	baseImages.BuildArchive = filepath.Join(root, "builds", "resolute-base-images", "build.oci")
	baseImages.RunArchive = filepath.Join(root, "builds", "resolute-base-images", "run.oci")

	tinyImages.RunArchive = filepath.Join(root, "builds", "resolute-tiny-images", "run.oci")

	staticImages.RunArchive = filepath.Join(root, "builds", "resolute-static-images", "run.oci")

	baseImagesNoStacks.BuildArchive = filepath.Join(root, "builds", "resolute-base-images-no-stack-id", "build.oci")
	baseImagesNoStacks.RunArchive = filepath.Join(root, "builds", "resolute-base-images-no-stack-id", "run.oci")

	tinyImagesNoStacks.RunArchive = filepath.Join(root, "builds", "resolute-tiny-images-no-stack-id", "run.oci")

	staticImagesNoStacks.RunArchive = filepath.Join(root, "builds", "resolute-static-images-no-stack-id", "run.oci")

	shared, err = setupSharedResources()
	Expect(err).NotTo(HaveOccurred())
	defer func() {
		Expect(cleanupSharedResources(shared)).To(Succeed())
	}()

	suite := spec.New("Acceptance", spec.Report(report.Terminal{}), spec.Parallel())
	suite("MetadataBaseImages", testMetadataBaseImages)
	suite("MetadataTinyImages", testMetadataTinyImages)
	suite("MetadataStaticImages", testMetadataStaticImages)
	suite("MetadataBaseImagesNoStacks", testMetadataBaseImagesNoStacks)
	suite("MetadataTinyImagesNoStacks", testMetadataTinyImagesNoStacks)
	suite("MetadataStaticImagesNoStacks", testMetadataStaticImagesNoStacks)
	suite("BuildpackIntegrationBaseImages", testBuildpackIntegrationBaseImages)
	suite("BuildpackIntegrationTinyImages", testBuildpackIntegrationTinyImages)
	suite("BuildpackIntegrationStaticImages", testBuildpackIntegrationStaticImages)
	suite("BuildpackIntegrationBaseImagesNoStacks", testBuildpackIntegrationBaseImagesNoStacks)
	suite("BuildpackIntegrationTinyImagesNoStacks", testBuildpackIntegrationTinyImagesNoStacks)
	suite("BuildpackIntegrationStaticImagesNoStacks", testBuildpackIntegrationStaticImagesNoStacks)
	suite.Run(t)
}

func setupSharedResources() (*sharedResources, error) {
	resources := &sharedResources{
		BaseBuildImage:         fmt.Sprintf("%s/resolute-base-build-image", RegistryUrl),
		BaseRunImage:           fmt.Sprintf("%s/resolute-base-run-image", RegistryUrl),
		BaseBuildImageNoStacks: fmt.Sprintf("%s/resolute-base-build-image-no-stacks", RegistryUrl),
		BaseRunImageNoStacks:   fmt.Sprintf("%s/resolute-base-run-image-no-stacks", RegistryUrl),
		TinyRunImage:           fmt.Sprintf("%s/resolute-tiny-run-image", RegistryUrl),
		TinyRunImageNoStacks:   fmt.Sprintf("%s/resolute-tiny-run-image-no-stacks", RegistryUrl),
		StaticRunImage:         fmt.Sprintf("%s/resolute-static-run-image", RegistryUrl),
		StaticRunImageNoStacks: fmt.Sprintf("%s/resolute-static-run-image-no-stacks", RegistryUrl),
	}

	images := []struct {
		archive string
		ref     string
	}{
		{baseImages.BuildArchive, resources.BaseBuildImage},
		{baseImages.RunArchive, resources.BaseRunImage},
		{tinyImages.RunArchive, resources.TinyRunImage},
		{staticImages.RunArchive, resources.StaticRunImage},
		{baseImagesNoStacks.BuildArchive, resources.BaseBuildImageNoStacks},
		{baseImagesNoStacks.RunArchive, resources.BaseRunImageNoStacks},
		{tinyImagesNoStacks.RunArchive, resources.TinyRunImageNoStacks},
		{staticImagesNoStacks.RunArchive, resources.StaticRunImageNoStacks},
	}

	for _, image := range images {
		if err := archiveToDaemon(image.archive, image.ref); err != nil {
			return nil, fmt.Errorf("pushing %s: %w", image.ref, err)
		}
	}

	builders := []struct {
		name  *string
		build string
		run   string
	}{
		{&resources.BaseBuilder, resources.BaseBuildImage, resources.BaseRunImage},
		{&resources.BaseBuilderNoStacks, resources.BaseBuildImageNoStacks, resources.BaseRunImageNoStacks},
	}

	for _, builder := range builders {
		builderName := fmt.Sprintf("builder-%s", uuid.NewString())
		if err := createBuilderFromImages(builder.build, builder.run, builderName); err != nil {
			return nil, err
		}
		*builder.name = builderName
	}

	return resources, nil
}

func createBuilderFromImages(buildImage, runImage, builderName string) error {
	configFile, err := os.CreateTemp("", "builder.toml")
	if err != nil {
		return fmt.Errorf("unable to create builder config: %w", err)
	}
	defer os.Remove(configFile.Name())

	_, err = fmt.Fprintf(configFile, `
[build]
  image = "%s:latest"

[run]

  [[run.images]]
    image = "%s:latest"

[[targets]]
  arch = "amd64"
  os = "linux"

[[targets]]
  arch = "arm64"
  os = "linux"
`,
		buildImage,
		runImage,
	)
	if err != nil {
		configFile.Close()
		return fmt.Errorf("unable to write builder config: %w", err)
	}
	if err := configFile.Close(); err != nil {
		return fmt.Errorf("unable to close builder config: %w", err)
	}

	logs, err := createBuilder(configFile.Name(), builderName)
	if err != nil {
		return fmt.Errorf("unable to create builder %s: %w\n%s", builderName, err, logs)
	}
	return nil
}

func cleanupSharedResources(resources *sharedResources) error {
	if resources == nil {
		return nil
	}

	docker := occam.NewDocker()
	refs := []string{
		resources.BaseBuilder,
		resources.BaseBuilderNoStacks,
		resources.BaseBuildImage,
		resources.BaseRunImage,
		resources.BaseBuildImageNoStacks,
		resources.BaseRunImageNoStacks,
		resources.TinyRunImage,
		resources.StaticRunImage,
		resources.TinyRunImageNoStacks,
		resources.StaticRunImageNoStacks,
	}

	var errs []error
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		if err := docker.Image.Remove.Execute(ref); err != nil {
			errs = append(errs, fmt.Errorf("unable to remove image %s: %w", ref, err))
		}
	}
	return errors.Join(errs...)
}

func createBuilder(config string, name string) (string, error) {
	buf := bytes.NewBuffer(nil)

	pack := pexec.NewExecutable("pack")
	err := pack.Execute(pexec.Execution{
		Stdout: buf,
		Stderr: buf,
		Args: []string{
			"builder",
			"create",
			name,
			fmt.Sprintf("--config=%s", config),
		},
	})
	return buf.String(), err
}

func archiveToDaemon(path, id string) error {
	tmpDir, err := os.MkdirTemp("", "oci-archive-")
	if err != nil {
		return fmt.Errorf("unable to create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tarReader, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("unable to open tar: %w", err)
	}
	defer tarReader.Close()

	err = vacation.NewTarArchive(tarReader).Decompress(tmpDir)
	if err != nil {
		return fmt.Errorf("unable to extract files: %w", err)
	}

	pathLayout, err := layout.FromPath(tmpDir)
	if err != nil {
		return fmt.Errorf("unable to load image from path %s: %w", tmpDir, err)
	}

	imageIndex, err := pathLayout.ImageIndex()
	if err != nil {
		return fmt.Errorf("unable to read image index: %w", err)
	}

	ref, err := name.ParseReference(id)
	if err != nil {
		return fmt.Errorf("unable to parse reference from %s: %w", id, err)
	}

	return remote.WriteIndex(ref, imageIndex, remote.WithAuthFromKeychain(authn.DefaultKeychain))
}
