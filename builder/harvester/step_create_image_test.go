// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package harvester

import (
	"reflect"
	"testing"

	"github.com/hashicorp/packer-plugin-sdk/multistep"

	hvclient "github.com/hulto/packer-plugin-harvester/builder/harvester/client"
)

func TestOutputImageStorageClassParameters(t *testing.T) {
	srcParams := map[string]string{"diskSelector": "vm-data", "numberOfReplicas": "1"}

	t.Run("nil_without_config_or_source", func(t *testing.T) {
		state := new(multistep.BasicStateBag)
		if got := outputImageStorageClassParameters(&Config{}, state); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
	})

	t.Run("copies_source_image_parameters", func(t *testing.T) {
		state := new(multistep.BasicStateBag)
		state.Put(sourceImageSCParamsStateKey, srcParams)

		got := outputImageStorageClassParameters(&Config{}, state)
		if !reflect.DeepEqual(got, srcParams) {
			t.Fatalf("expected %v, got %v", srcParams, got)
		}
		got["diskSelector"] = "changed"
		if srcParams["diskSelector"] != "vm-data" {
			t.Fatal("expected a copy, source parameters were modified")
		}
	})

	t.Run("config_overrides_source", func(t *testing.T) {
		state := new(multistep.BasicStateBag)
		state.Put(sourceImageSCParamsStateKey, srcParams)
		cfg := &Config{OutputImageStorageClassParameters: map[string]string{"numberOfReplicas": "3"}}

		got := outputImageStorageClassParameters(cfg, state)
		if want := map[string]string{"numberOfReplicas": "3"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("expected %v, got %v", want, got)
		}
	})

	t.Run("empty_source_parameters", func(t *testing.T) {
		state := new(multistep.BasicStateBag)
		state.Put(sourceImageSCParamsStateKey, map[string]string(nil))
		if got := outputImageStorageClassParameters(&Config{}, state); got != nil {
			t.Fatalf("expected nil, got %v", got)
		}
	})
}

func TestImageReadiness(t *testing.T) {
	cond := func(condType, status, msg string) hvclient.VirtualMachineImageCondition {
		return hvclient.VirtualMachineImageCondition{Type: condType, Status: status, Message: msg}
	}
	tests := []struct {
		name      string
		status    hvclient.VirtualMachineImageStatus
		wantReady bool
		wantErr   bool
	}{
		{"importing", hvclient.VirtualMachineImageStatus{Progress: 42, Conditions: []hvclient.VirtualMachineImageCondition{
			cond("Initialized", "True", ""), cond("Imported", "Unknown", ""),
		}}, false, false},
		{"imported", hvclient.VirtualMachineImageStatus{Progress: 100, Conditions: []hvclient.VirtualMachineImageCondition{
			cond("Imported", "True", ""), cond("Initialized", "True", ""), cond("RetryLimitExceeded", "False", ""),
		}}, true, false},
		{"retrying", hvclient.VirtualMachineImageStatus{Conditions: []hvclient.VirtualMachineImageCondition{
			cond("Imported", "False", ""), cond("RetryLimitExceeded", "False", "retry attempted 1/3"),
		}}, false, false},
		{"retry_limit_exceeded", hvclient.VirtualMachineImageStatus{Conditions: []hvclient.VirtualMachineImageCondition{
			cond("Imported", "False", ""), cond("RetryLimitExceeded", "True", "boom"),
		}}, false, true},
		{"no_status", hvclient.VirtualMachineImageStatus{}, false, false},
		{"legacy_active_phase", hvclient.VirtualMachineImageStatus{Phase: "Active"}, true, false},
		{"legacy_failed_phase", hvclient.VirtualMachineImageStatus{Phase: "Failed"}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ready, err := imageReadiness(&hvclient.VirtualMachineImage{Status: tt.status})
			if ready != tt.wantReady || (err != nil) != tt.wantErr {
				t.Fatalf("got ready=%v err=%v, want ready=%v err=%v", ready, err, tt.wantReady, tt.wantErr)
			}
		})
	}
}

func TestImageStorageClass(t *testing.T) {
	img := &hvclient.VirtualMachineImage{}
	if got := imageStorageClass(img); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
	img.ObjectMeta.Annotations = map[string]string{hvclient.AnnotationStorageClassName: "from-annotation"}
	if got := imageStorageClass(img); got != "from-annotation" {
		t.Fatalf("expected annotation value, got %q", got)
	}
	img.Spec.TargetStorageClassName = "from-spec"
	if got := imageStorageClass(img); got != "from-spec" {
		t.Fatalf("expected spec value, got %q", got)
	}
}

func TestOutputImageStorageClass(t *testing.T) {
	state := new(multistep.BasicStateBag)
	if got := outputImageStorageClass(&Config{}, state); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
	state.Put(sourceImageStorageClassStateKey, "simple-longhorn-vmdata")
	if got := outputImageStorageClass(&Config{}, state); got != "simple-longhorn-vmdata" {
		t.Fatalf("expected source image class, got %q", got)
	}
	if got := outputImageStorageClass(&Config{OutputImageStorageClass: "other"}, state); got != "other" {
		t.Fatalf("expected config value, got %q", got)
	}
}
