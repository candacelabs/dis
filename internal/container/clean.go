package container

import (
	"context"
	"fmt"
	"path"

	"github.com/candacelabs/dis/internal/forward"
	"github.com/docker/docker/api/types"
	containertypes "github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/errdefs"
)

func (cfg *Config) managedLabels() map[string]string {
	return map[string]string{"dis.project": cfg.ProjectName, "dis.managed": "true"}
}

func addImageVolumes(host *containertypes.HostConfig, volumes map[string]struct{}, labels map[string]string) {
	// An explicit mount or tmpfs overrides the corresponding image VOLUME.
	occupied := make(map[string]bool)
	for _, existing := range host.Mounts {
		occupied[path.Clean(existing.Target)] = true
	}
	for target := range host.Tmpfs {
		occupied[path.Clean(target)] = true
	}
	for target := range volumes {
		if !occupied[path.Clean(target)] {
			host.Mounts = append(host.Mounts, mount.Mount{
				Type: mount.TypeVolume, Target: target,
				VolumeOptions: &mount.VolumeOptions{Labels: labels},
			})
		}
	}
}

// Clean removes only this project's Docker resources, even after Down.
func (m *Manager) Clean(ctx context.Context) error {
	cfg := m.config
	current, err := m.client.ContainerInspect(ctx, cfg.ContainerName)
	if err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("failed to inspect container: %w", err)
	}
	hasContainer := err == nil
	if hasContainer && (current.Config == nil || current.Config.Labels["dis.managed"] != "true" || current.Config.Labels["dis.project"] != cfg.ProjectName) {
		return fmt.Errorf("refusing to remove unrelated container %s", cfg.ContainerName)
	}

	image, _, err := m.client.ImageInspectWithRaw(ctx, cfg.ImageName)
	if err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("failed to inspect image: %w", err)
	}
	hasImage := err == nil
	if hasImage && (image.Config == nil || image.Config.Labels["dis.project"] != cfg.ProjectName || image.Config.Labels["dis.dockerfile.hash"] == "") {
		return fmt.Errorf("refusing to remove unrelated image %s", cfg.ImageName)
	}

	if hasContainer {
		if err := m.down(ctx, current.ID, true); err != nil {
			return err
		}
	}

	owned := filters.NewArgs()
	for key, value := range cfg.managedLabels() {
		owned.Add("label", key+"="+value)
	}
	volumes, err := m.client.VolumeList(ctx, volume.ListOptions{Filters: owned})
	if err != nil {
		return fmt.Errorf("failed to list project volumes: %w", err)
	}
	// Older versions gave history a fixed name but no labels. Require a
	// matching dis image before considering that legacy volume.
	if hasImage {
		name := forward.HistoryVolume(cfg.ProjectName, cfg.Shell).Source
		history, err := m.client.VolumeInspect(ctx, name)
		if err != nil && !errdefs.IsNotFound(err) {
			return fmt.Errorf("failed to inspect shell history: %w", err)
		}
		if err == nil && len(history.Labels) == 0 {
			volumes.Volumes = append(volumes.Volumes, &history)
		}
	}
	for _, v := range volumes.Volumes {
		if err := m.client.VolumeRemove(ctx, v.Name, false); err != nil && !errdefs.IsNotFound(err) {
			return fmt.Errorf("failed to remove volume %s: %w", v.Name, err)
		}
	}

	if hasImage {
		_, err = m.client.ImageRemove(ctx, cfg.ImageName, types.ImageRemoveOptions{PruneChildren: true})
		if err != nil && !errdefs.IsNotFound(err) {
			return fmt.Errorf("failed to remove image %s: %w", cfg.ImageName, err)
		}
	}
	return nil
}
