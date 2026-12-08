// Copyright IBM Corp. 2020, 2025
// SPDX-License-Identifier: MPL-2.0

package harvester

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"

	hvclient "github.com/hulto/packer-plugin-harvester/builder/harvester/client"
)

// StepCreateImage exports the build VM's root disk as a new
// VirtualMachineImage in Harvester.
type StepCreateImage struct {
	Config    *Config
	imageName string
}

// Run creates the output VirtualMachineImage.
func (s *StepCreateImage) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packersdk.Ui)
	client := state.Get("client").(*hvclient.HarvesterClient)

	vmName, ok := state.Get("vm_name").(string)
	if !ok || vmName == "" {
		ui.Error("vm_name not found in state")
		state.Put("error", fmt.Errorf("vm_name missing from state"))
		return multistep.ActionHalt
	}

	cfg := s.Config
	displayName := cfg.OutputImageName
	if displayName == "" {
		displayName = "packer-" + vmName
	}

	// The root disk PVC has the same name as <vmName>-disk-0 (set in StepCreateVM).
	rootDiskPVC := vmName + "-disk-0"

	if cfg.OutputImageName != "" && forceOutputImage(cfg) {
		if err := deleteExistingOutputImages(client, cfg, ui); err != nil {
			ui.Error(err.Error())
			state.Put("error", err)
			return multistep.ActionHalt
		}
	}

	s.imageName = fmt.Sprintf("packer-%s", randomHex(8))

	ui.Say(fmt.Sprintf("Creating Harvester image %q from PVC %q...", displayName, rootDiskPVC))

	img := &hvclient.VirtualMachineImage{
		TypeMeta: hvclient.TypeMeta{
			APIVersion: "harvesterhci.io/v1beta1",
			Kind:       "VirtualMachineImage",
		},
		ObjectMeta: hvclient.ObjectMeta{
			Name:      s.imageName,
			Namespace: cfg.OutputImageNamespace,
		},
		Spec: hvclient.VirtualMachineImageSpec{
			DisplayName:            displayName,
			SourceType:             "export-from-volume",
			PVCName:                rootDiskPVC,
			PVCNamespace:           cfg.Namespace,
			StorageClassParameters: outputImageStorageClassParameters(cfg, state),
		},
	}
	if sc := outputImageStorageClass(cfg, state); sc != "" {
		img.ObjectMeta.Annotations = map[string]string{hvclient.AnnotationStorageClassName: sc}
		img.Spec.TargetStorageClassName = sc
		ui.Say(fmt.Sprintf("Output image storage class: %s", sc))
	}

	created, err := client.CreateVMImage(img)
	if err != nil {
		ui.Error(fmt.Sprintf("Failed to create VirtualMachineImage: %s", err))
		state.Put("error", err)
		return multistep.ActionHalt
	}

	ui.Say(fmt.Sprintf("VirtualMachineImage %q created, waiting for it to be ready...", created.ObjectMeta.Name))
	// Harvester sets the parameters at creation (from the image's
	// StorageClass): print the stored ones, not the ones sent.
	ui.Say(fmt.Sprintf("Output image storage class parameters: %v", created.Spec.StorageClassParameters))

	// Wait for the image to be imported.
	if err := s.waitForImage(ctx, client, cfg.OutputImageNamespace, s.imageName, ui); err != nil {
		state.Put("error", err)
		return multistep.ActionHalt
	}

	ui.Say(fmt.Sprintf("Image %q is ready in namespace %q", displayName, cfg.OutputImageNamespace))
	state.Put("image_name", s.imageName)
	state.Put("image_display_name", displayName)
	return multistep.ActionContinue
}

// waitForImage polls until the VirtualMachineImage is imported.
func (s *StepCreateImage) waitForImage(ctx context.Context, client *hvclient.HarvesterClient,
	namespace, name string, ui packersdk.Ui) error {

	timeout := 30 * time.Minute
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		img, err := client.GetVMImage(namespace, name)
		if err != nil {
			ui.Say(fmt.Sprintf("Waiting for image %q: %s", name, err))
			time.Sleep(10 * time.Second)
			continue
		}

		ready, err := imageReadiness(img)
		if err != nil {
			return fmt.Errorf("image %q: %w", name, err)
		}
		if ready {
			return nil
		}
		ui.Say(fmt.Sprintf("Image import progress: %d%%", img.Status.Progress))

		time.Sleep(10 * time.Second)
	}
	return fmt.Errorf("timeout waiting for image %q to be imported", name)
}

// deleteExistingOutputImages deletes the images named output_image_name and
// waits until they are gone, so the new image can take the name.
func deleteExistingOutputImages(client *hvclient.HarvesterClient, cfg *Config, ui packersdk.Ui) error {
	existing, err := client.FindVMImagesByDisplayName(cfg.OutputImageNamespace, cfg.OutputImageName)
	if err != nil {
		return fmt.Errorf("look up existing output image %q: %w", cfg.OutputImageName, err)
	}
	for _, img := range existing {
		ui.Say(fmt.Sprintf("Deleting existing image %q (%s) to replace it...", cfg.OutputImageName, img.ObjectMeta.Name))
		if err := client.DeleteVMImage(cfg.OutputImageNamespace, img.ObjectMeta.Name); err != nil && !hvclient.IsNotFoundError(err) {
			return fmt.Errorf("replace output image %q: %w", cfg.OutputImageName, err)
		}
		if err := client.WaitForVMImageDeleted(cfg.OutputImageNamespace, img.ObjectMeta.Name, 5*time.Minute); err != nil {
			return fmt.Errorf("replace output image %q: %w", cfg.OutputImageName, err)
		}
	}
	return nil
}

// imageReadiness reports whether a VirtualMachineImage is imported, or an
// error once Harvester has given up on it. Harvester signals both with
// conditions (it sets no status.phase); phase is kept for older versions.
func imageReadiness(img *hvclient.VirtualMachineImage) (bool, error) {
	if c := img.Status.Condition(hvclient.ImageConditionImported); c != nil && c.Status == "True" {
		return true, nil
	}
	if c := img.Status.Condition(hvclient.ImageConditionRetryLimitExceeded); c != nil && c.Status == "True" {
		return false, fmt.Errorf("import failed, retry limit exceeded: %s", c.Message)
	}
	switch img.Status.Phase {
	case "Active":
		return true, nil
	case "Failed":
		return false, fmt.Errorf("entered Failed phase: %s", img.Status.Message)
	}
	return false, nil
}

// imageStorageClass returns the StorageClass a VirtualMachineImage is based
// on: its spec.targetStorageClassName, else its storage class annotation.
func imageStorageClass(img *hvclient.VirtualMachineImage) string {
	if img.Spec.TargetStorageClassName != "" {
		return img.Spec.TargetStorageClassName
	}
	return img.ObjectMeta.Annotations[hvclient.AnnotationStorageClassName]
}

// outputImageStorageClass returns the StorageClass of the output image:
// output_image_storage_class, else the clone source image's StorageClass.
func outputImageStorageClass(cfg *Config, state multistep.StateBag) string {
	if cfg.OutputImageStorageClass != "" {
		return cfg.OutputImageStorageClass
	}
	sc, _ := state.Get(sourceImageStorageClassStateKey).(string)
	return sc
}

// Cleanup removes the output image if the build failed (but not on success).
func (s *StepCreateImage) Cleanup(state multistep.StateBag) {
	if s.imageName == "" {
		return
	}
	// Only clean up if there was an error.
	if _, ok := state.GetOk("error"); !ok {
		return
	}

	ui := state.Get("ui").(packersdk.Ui)
	client := state.Get("client").(*hvclient.HarvesterClient)

	ui.Say(fmt.Sprintf("Removing failed image %q...", s.imageName))
	if err := client.DeleteVMImage(s.Config.OutputImageNamespace, s.imageName); err != nil {
		ui.Error(fmt.Sprintf("Warning: failed to delete image %q: %s", s.imageName, err))
	}
}

// outputImageStorageClassParameters returns the storage class parameters for
// the output image: the configured ones, else those of the clone source image
// (so e.g. its diskSelector carries over), else nil to let Harvester default.
func outputImageStorageClassParameters(cfg *Config, state multistep.StateBag) map[string]string {
	src := cfg.OutputImageStorageClassParameters
	if len(src) == 0 {
		src, _ = state.Get(sourceImageSCParamsStateKey).(map[string]string)
	}
	if len(src) == 0 {
		return nil
	}
	params := make(map[string]string, len(src))
	for k, v := range src {
		params[k] = v
	}
	return params
}
