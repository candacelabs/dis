package container

import (
	"context"
	"os"
	"path/filepath"

	"github.com/docker/docker/api/types"
	containertypes "github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

var _ = Describe("Docker runtime selection", func() {
	DescribeTable("passes the runtime to Docker at creation", func(ctx SpecContext, runtime string) {
		dir := filepath.Join(GinkgoT().TempDir(), ".dis")
		Expect(os.Mkdir(dir, 0o755)).To(Succeed())
		cfg := &Config{DockerfilePath: filepath.Join(dir, "Dockerfile"), Runtime: runtime}
		if runtime == "runsc" {
			cfg.Annotations = map[string]string{"dev.gvisor.flag.host-uds": "open"}
		}
		Expect(os.WriteFile(cfg.DockerfilePath, []byte("FROM alpine\n"), 0o644)).To(Succeed())
		var created *containertypes.HostConfig
		docker := &mockDockerClient{
			containerCreateFn: func(_ context.Context, _ *containertypes.Config, host *containertypes.HostConfig,
				_ *network.NetworkingConfig, _ *ocispec.Platform, _ string) (containertypes.CreateResponse, error) {
				created = host
				return containertypes.CreateResponse{ID: "demo"}, nil
			},
		}
		Expect(NewManagerWithClient(cfg, docker).Up(ctx)).To(Succeed())
		Expect(created.Runtime).To(Equal(runtime))
		Expect(created.Annotations).To(Equal(cfg.Annotations))
	}, Entry("daemon default", ""), Entry("gVisor", "runsc"))

	It("reports the actual runtime and refuses reuse on a mismatch", func(ctx SpecContext) {
		docker := &mockDockerClient{
			containerInspectFn: func(context.Context, string) (types.ContainerJSON, error) {
				return types.ContainerJSON{ContainerJSONBase: &types.ContainerJSONBase{
					State:      &types.ContainerState{Running: true},
					HostConfig: &containertypes.HostConfig{Runtime: "runc"},
				}}, nil
			},
		}
		cfg := &Config{ContainerName: "dis-demo-dev", Runtime: "runsc"}
		manager := NewManagerWithClient(cfg, docker)
		Expect(manager.Up(ctx)).To(MatchError(ContainSubstring("runsc")))
		status, err := manager.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(status.Runtime).To(Equal("runc"))
		cfg.Runtime = "runc"
		Expect(manager.Up(ctx)).To(Succeed())
	})
})
