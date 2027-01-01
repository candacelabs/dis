package container

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=transport_mock_test.go -package=container net/http RoundTripper

import (
	"io"
	"net/http"
	"strings"

	containertypes "github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"
)

var _ = Describe("project cleanup", func() {
	var transport *MockRoundTripper
	var manager *Manager
	var containerDelete *http.Request

	BeforeEach(func() {
		transport = NewMockRoundTripper(gomock.NewController(GinkgoT()))
		docker, err := client.NewClientWithOpts(client.WithVersion("1.44"),
			client.WithHTTPClient(&http.Client{Transport: transport}))
		Expect(err).NotTo(HaveOccurred())
		manager = NewManagerWithClient(&Config{
			ProjectName: "demo", ContainerName: "dis-demo-dev", ImageName: "dis-demo",
		}, docker)
	})

	// Exercise Docker's real request encoding, including the scope of deletes.
	expect := func(method, path string, status int, response string) {
		transport.EXPECT().RoundTrip(gomock.Cond(func(r *http.Request) bool {
			return r.Method == method && r.URL.Path == "/v1.44"+path
		})).DoAndReturn(func(r *http.Request) (*http.Response, error) {
			if path == "/volumes" {
				Expect(r.URL.Query().Get("filters")).To(MatchJSON(
					`{"label":{"dis.project=demo":true,"dis.managed=true":true}}`))
			}
			if method == http.MethodDelete {
				if strings.HasPrefix(path, "/containers/") {
					containerDelete = r
				} else {
					Expect(r.URL.Query()).NotTo(HaveKey("force"))
				}
				if strings.HasPrefix(path, "/images/") {
					Expect(r.URL.Query().Get("noprune")).To(Equal("1"))
				}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response)),
				Header: http.Header{"Content-Type": {"application/json"}}}, nil
		})
	}

	const missing = `{"message":"not found"}`
	const image = `{"Config":{"Labels":{"dis.project":"demo","dis.dockerfile.hash":"abc"}}}`

	It("keeps anonymous volumes on down, but removes them on a direct clean", func(ctx SpecContext) {
		expect("POST", "/containers/dis-demo-dev/stop", 204, "")
		expect("DELETE", "/containers/dis-demo-dev", 204, "")
		Expect(manager.Down(ctx)).To(Succeed())
		Expect(containerDelete.URL.Query()).NotTo(HaveKey("v"))

		expect("GET", "/containers/dis-demo-dev/json", 200, `{"Id":"abc","Config":{"Labels":{"dis.project":"demo","dis.managed":"true"}}}`)
		expect("GET", "/images/dis-demo/json", 404, missing)
		expect("POST", "/containers/abc/stop", 204, "")
		expect("DELETE", "/containers/abc", 204, "")
		expect("GET", "/volumes", 200, `{"Volumes":[]}`)
		Expect(manager.Clean(ctx)).To(Succeed())
		Expect(containerDelete.URL.Query().Get("v")).To(Equal("1"))
	})

	It("removes volumes from successive runs after down and tolerates a second clean", func(ctx SpecContext) {
		expect("GET", "/containers/dis-demo-dev/json", 404, missing)
		expect("GET", "/images/dis-demo/json", 200, image)
		expect("GET", "/volumes", 200, `{"Volumes":[{"Name":"first"},{"Name":"second"},{"Name":"dis-demo-history"}]}`)
		expect("DELETE", "/volumes/first", 404, missing)
		expect("DELETE", "/volumes/second", 204, "")
		expect("DELETE", "/volumes/dis-demo-history", 204, "")
		expect("DELETE", "/images/dis-demo", 200, "[]")
		Expect(manager.Clean(ctx)).To(Succeed())

		expect("GET", "/containers/dis-demo-dev/json", 404, missing)
		expect("GET", "/images/dis-demo/json", 404, missing)
		expect("GET", "/volumes", 200, `{"Volumes":[]}`)
		Expect(manager.Clean(ctx)).To(Succeed())
	})

	It("refuses to stop a container that only matches by name", func(ctx SpecContext) {
		expect("GET", "/containers/dis-demo-dev/json", 200, `{"Config":{"Labels":{"dis.project":"other","dis.managed":"true"}}}`)
		Expect(manager.Clean(ctx)).To(MatchError(ContainSubstring("unrelated container")))
	})

	It("leaves a replacement image and the running container alone on a tag collision", func(ctx SpecContext) {
		expect("GET", "/containers/dis-demo-dev/json", 200, `{"Id":"abc","Config":{"Labels":{"dis.project":"demo","dis.managed":"true"}}}`)
		expect("GET", "/images/dis-demo/json", 200, `{"Config":{"Labels":{}}}`)
		Expect(manager.Clean(ctx)).To(MatchError(ContainSubstring("unrelated image")))
	})

	It("leaves an unlabeled history volume alone even when the project image exists", func(ctx SpecContext) {
		expect("GET", "/containers/dis-demo-dev/json", 404, missing)
		expect("GET", "/images/dis-demo/json", 200, image)
		expect("GET", "/volumes", 200, `{"Volumes":[]}`)
		expect("DELETE", "/images/dis-demo", 200, "[]")
		Expect(manager.Clean(ctx)).To(Succeed())
	})

	It("surfaces an in-use managed history volume without forcing its removal", func(ctx SpecContext) {
		expect("GET", "/containers/dis-demo-dev/json", 404, missing)
		expect("GET", "/images/dis-demo/json", 200, image)
		expect("GET", "/volumes", 200, `{"Volumes":[{"Name":"dis-demo-history","Labels":{"dis.project":"demo","dis.managed":"true"}}]}`)
		expect("DELETE", "/volumes/dis-demo-history", 409, `{"message":"volume in use"}`)
		Expect(manager.Clean(ctx)).To(MatchError(ContainSubstring("volume in use")))
	})

	It("labels only implicit volumes when a base image also declares the workspace and tmpfs", func() {
		workspace := mount.Mount{Type: mount.TypeBind, Source: "/checkout", Target: "/workspace"}
		host := &containertypes.HostConfig{Mounts: []mount.Mount{workspace}, Tmpfs: map[string]string{"/tmp": "rw"}}
		addImageVolumes(host, map[string]struct{}{"/workspace/": {}, "/tmp": {}, "/data": {}}, manager.config.managedLabels())
		Expect(host.Mounts).To(ConsistOf(workspace, mount.Mount{
			Type: mount.TypeVolume, Target: "/data",
			VolumeOptions: &mount.VolumeOptions{Labels: map[string]string{"dis.project": "demo", "dis.managed": "true"}},
		}))
	})
})

var _ = Describe("Explicit dis.mounts", func() {
	It("keeps named volumes separate from managed volumes and bind mounts", func() {
		cfg := &Config{
			DockerfilePath: "/project/.dis/Dockerfile",
			WorkspaceDir:   "/workspace",
			WorkspaceRO:    true,
			ExtraMounts: []Mount{
				{Source: "project_data", Target: "/data", ReadOnly: true},
				{Source: "./socket", Target: "/workspace/socket"},
			},
		}
		mounts, _, err := NewManagerWithClient(cfg, nil).assembleMounts()
		Expect(err).NotTo(HaveOccurred())
		Expect(mounts).To(ContainElements(
			mount.Mount{Type: mount.TypeBind, Source: "/project", Target: "/workspace", ReadOnly: true},
			mount.Mount{Type: mount.TypeVolume, Source: "project_data", Target: "/data", ReadOnly: true,
				VolumeOptions: &mount.VolumeOptions{NoCopy: true}},
			mount.Mount{Type: mount.TypeBind, Source: "/project/socket", Target: "/workspace/socket"},
		))
		host := &containertypes.HostConfig{Mounts: mounts}
		addImageVolumes(host, map[string]struct{}{"/data": {}}, cfg.managedLabels())
		Expect(host.Mounts).To(HaveLen(len(mounts)))
	})
})
