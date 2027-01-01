package config

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Dockerfile labels", func() {
	resolve := func(dockerfile string) *DisConfig {
		project := filepath.Join(GinkgoT().TempDir(), "memory-project")
		Expect(os.MkdirAll(filepath.Join(project, ".dis"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(project, ".dis", "Dockerfile"), []byte(dockerfile), 0o644)).To(Succeed())
		config, err := ResolveConfig(project)
		Expect(err).NotTo(HaveOccurred())
		return config
	}

	It("selects a Docker runtime only when requested", func() {
		Expect(resolve("FROM ubuntu\n").Runtime).To(BeEmpty())
		Expect(resolve("FROM ubuntu\nLABEL dis.runtime=\"runsc\"\n").Runtime).To(Equal("runsc"))
	})

	It("reads the workspace and extra mount modes independently", func() {
		Expect(resolve("FROM debian").WorkspaceRO).To(BeFalse())
		cfg := resolve(`FROM debian
LABEL dis.workspace="/workspace:ro"
LABEL dis.mounts="db_data:/data:ro,./socket:/workspace/socket"`)
		Expect(cfg.WorkspaceDir).To(Equal("/workspace"))
		Expect(cfg.WorkspaceRO).To(BeTrue())
		Expect(cfg.ExtraMounts).To(ConsistOf(
			Mount{Source: "db_data", Target: "/data", ReadOnly: true},
			Mount{Source: "./socket", Target: "/workspace/socket"},
		))
	})

	It("passes only explicitly prefixed annotations to the runtime", func() {
		cfg := resolve(`FROM debian
LABEL dis.runtime="runsc"
LABEL dis.annotation.dev.gvisor.flag.host-uds="open"
LABEL dis.annotation.example.note="two words"`)
		Expect(cfg.Annotations).To(Equal(map[string]string{
			"dev.gvisor.flag.host-uds": "open",
			"example.note":             "two words",
		}))
	})

	It("reads dis.tmpfs as a list of container paths, ignoring blanks", func() {
		config := resolve("FROM ubuntu:22.04\nLABEL dis.tmpfs=\"/tmp, /cache,\"\n")
		Expect(config.Tmpfs).To(Equal([]string{"/tmp", "/cache"}))
	})

	It("mounts nothing in memory without the label", func() {
		Expect(resolve("FROM ubuntu:22.04\n").Tmpfs).To(BeEmpty())
	})
})
