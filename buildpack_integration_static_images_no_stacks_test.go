package acceptance_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/sclevine/spec"

	. "github.com/onsi/gomega"

	"github.com/paketo-buildpacks/occam"
	. "github.com/paketo-buildpacks/occam/matchers"
)

func testBuildpackIntegrationStaticImagesNoStacks(t *testing.T, context spec.G, it spec.S) {
	var (
		Expect     = NewWithT(t).Expect
		Eventually = NewWithT(t).Eventually

		goDistBuildpack  string
		goBuildBuildpack string

		pack    occam.Pack
		docker  occam.Docker
		source  string
		name    string
		builder string

		image     occam.Image
		container occam.Container

		runImageID string
	)

	it.Before(func() {
		var err error

		pack = occam.NewPack().WithVerbose()
		docker = occam.NewDocker()
		builder = shared.BaseBuilderNoStacks
		runImageID = shared.StaticRunImageNoStacks

		name, err = occam.RandomName()
		Expect(err).NotTo(HaveOccurred())

		goDistBuildpack = "docker.io/paketobuildpacks/go-dist"
		goBuildBuildpack = "docker.io/paketobuildpacks/go-build"

		source, err = occam.Source(filepath.Join("integration", "testdata", "go_simple_app"))
		Expect(err).NotTo(HaveOccurred())
	})

	it.After(func() {
		Expect(docker.Container.Remove.Execute(container.ID)).To(Succeed())
		Expect(docker.Image.Remove.Execute(image.ID)).To(Succeed())
		Expect(docker.Volume.Remove.Execute(occam.CacheVolumeNames(name))).To(Succeed())

		Expect(os.RemoveAll(source)).To(Succeed())
	})

	it("builds an app with a buildpack", func() {
		var err error
		var logs fmt.Stringer
		image, logs, err = pack.WithNoColor().Build.
			WithBuildpacks(
				goDistBuildpack,
				goBuildBuildpack,
			).
			WithEnv(map[string]string{
				"BP_LOG_LEVEL":      "DEBUG",
				"CGO_ENABLED":       "0",
				"BP_GO_BUILD_FLAGS": "-buildmode=default",
			}).
			WithPullPolicy("if-not-present").
			WithRunImage(runImageID).
			WithBuilder(builder).
			Execute(name, source)
		Expect(err).ToNot(HaveOccurred(), logs.String)

		Expect(logs.String()).To(ContainSubstring("Using provided run-image '%s'", runImageID))

		container, err = docker.Container.Run.
			WithEnv(map[string]string{"PORT": "8080"}).
			WithPublish("8080").
			WithPublishAll().
			Execute(image.ID)
		Expect(err).NotTo(HaveOccurred())

		Eventually(container).Should(BeAvailable())
		Eventually(container).Should(Serve(MatchRegexp(`go1.*`)).OnPort(8080))
	})
}
