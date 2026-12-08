// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package harvester

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"

	hvclient "github.com/hulto/packer-plugin-harvester/builder/harvester/client"
)

// StepCheckOutputImage fails the build before any VM is created when an
// image named output_image_name already exists and replacing it was not
// asked for (force_output_image or packer build -force).
type StepCheckOutputImage struct {
	Config *Config
}

// Run checks the output image name.
func (s *StepCheckOutputImage) Run(_ context.Context, state multistep.StateBag) multistep.StepAction {
	cfg := s.Config
	if cfg.OutputImageName == "" {
		// The default name, packer-<vm name>, is unique.
		return multistep.ActionContinue
	}

	ui := state.Get("ui").(packersdk.Ui)
	client := state.Get("client").(*hvclient.HarvesterClient)

	existing, err := client.FindVMImagesByDisplayName(cfg.OutputImageNamespace, cfg.OutputImageName)
	if err != nil {
		state.Put("error", fmt.Errorf("check output image %q: %w", cfg.OutputImageName, err))
		return multistep.ActionHalt
	}
	if err := existingOutputImageError(cfg, existing); err != nil {
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}
	if len(existing) > 0 {
		ui.Say(fmt.Sprintf("Output image %q exists (%s): it will be replaced after provisioning",
			cfg.OutputImageName, imageNames(existing)))
	}
	return multistep.ActionContinue
}

// Cleanup does nothing.
func (s *StepCheckOutputImage) Cleanup(multistep.StateBag) {}

// forceOutputImage reports whether an existing output image may be replaced.
func forceOutputImage(cfg *Config) bool {
	return cfg.ForceOutputImage || cfg.PackerForce
}

// existingOutputImageError returns an error when images named
// output_image_name exist and may not be replaced.
func existingOutputImageError(cfg *Config, existing []hvclient.VirtualMachineImage) error {
	if len(existing) == 0 || forceOutputImage(cfg) {
		return nil
	}
	return fmt.Errorf("output image %q already exists in namespace %q (%s): set force_output_image = true or run packer build -force to replace it",
		cfg.OutputImageName, cfg.OutputImageNamespace, imageNames(existing))
}

func imageNames(images []hvclient.VirtualMachineImage) string {
	names := make([]string, 0, len(images))
	for _, img := range images {
		names = append(names, img.ObjectMeta.Name)
	}
	return strings.Join(names, ", ")
}
