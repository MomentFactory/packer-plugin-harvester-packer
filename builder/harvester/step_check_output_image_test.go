// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package harvester

import (
	"strings"
	"testing"

	"github.com/hashicorp/packer-plugin-sdk/common"

	hvclient "github.com/hulto/packer-plugin-harvester/builder/harvester/client"
)

func TestExistingOutputImageError(t *testing.T) {
	existing := []hvclient.VirtualMachineImage{{ObjectMeta: hvclient.ObjectMeta{Name: "image-abc"}}}

	if err := existingOutputImageError(&Config{OutputImageName: "img"}, nil); err != nil {
		t.Fatalf("no existing image: unexpected error %v", err)
	}
	err := existingOutputImageError(&Config{OutputImageName: "img", OutputImageNamespace: "ns"}, existing)
	if err == nil || !strings.Contains(err.Error(), "image-abc") || !strings.Contains(err.Error(), "force_output_image") {
		t.Fatalf("expected an error naming the image and the option, got %v", err)
	}
	if err := existingOutputImageError(&Config{OutputImageName: "img", ForceOutputImage: true}, existing); err != nil {
		t.Fatalf("force_output_image: unexpected error %v", err)
	}
	cfg := &Config{OutputImageName: "img", PackerConfig: common.PackerConfig{PackerForce: true}}
	if err := existingOutputImageError(cfg, existing); err != nil {
		t.Fatalf("packer -force: unexpected error %v", err)
	}
}
