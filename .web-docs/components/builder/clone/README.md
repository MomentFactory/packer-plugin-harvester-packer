by cloning an existing `VirtualMachineImage`, booting a VM from the clone,
running provisioners, and exporting the customised disk as a new
`VirtualMachineImage`.

**Requirements**

- A running Harvester cluster (v1.0+) accessible from the machine running Packer.
- A Kubernetes service-account bearer token **or** a kubeconfig file with sufficient
  permissions to create and manage `VirtualMachine`, `VirtualMachineInstance`,
  and `VirtualMachineImage` resources.
- The source image must already exist in Harvester as a `VirtualMachineImage`.

**How it works**

1. A temporary `VirtualMachine` is created with a root disk cloned from the
   specified source image.
2. The VM is started.
3. Packer waits for the VM to become `Running` and connects via SSH (or WinRM).
4. Provisioners run inside the guest to apply customisations.
5. The VM is stopped gracefully.
6. A new `VirtualMachineImage` is exported from the customised root disk.
7. The temporary VM is cleaned up.

<!-- Builder Configuration Fields -->

**Required**

- `harvester_url` (string) - Base URL of the Harvester API server,
  e.g. `https://192.168.1.100:6443`. Required unless `kubeconfig` is set.

- `source_image_name` (string) - Name (or display name) of the source
  `VirtualMachineImage` in Harvester to clone as the root disk.

- `ssh_username` (string) - Username to use for SSH access.

**Optional**

- `kubeconfig` (string) - Path to a kubeconfig file. When set, the server URL,
  CA certificate, and credentials are read from the file. An explicit `token`
  or `harvester_url` in the builder config takes priority over the values in
  the kubeconfig. If the kubeconfig user has no bearer token and provides a
  client certificate + key pair, mTLS authentication is used automatically.
  When `kubeconfig` is empty the plugin falls back to the `$KUBECONFIG`
  environment variable, then `~/.kube/config`.

- `namespace` (string) - Kubernetes namespace for VM resources. Defaults to
  `default`.

- `token` (string) - Kubernetes service-account bearer token for authenticating
  against the Harvester API.

- `skip_tls_verify` (bool) - Disable TLS certificate verification. Not
  recommended for production. Defaults to `false`.

- `vm_name` (string) - Name of the temporary build VM. Auto-generated when
  omitted.

- `cpu_cores` (int) - Number of vCPU cores for the build VM. Defaults to `2`.

- `memory_mb` (int) - RAM for the build VM in megabytes. Defaults to `2048`.

- `disk_size` (string) - Size of the root disk, e.g. `"40Gi"`. Defaults to
  `"40Gi"`.

- `storage_class` (string) - Kubernetes StorageClass for persistent volumes.
  Defaults to `"harvester-longhorn"`. Not used for the root disk, which always
  takes the source image's storage class: Harvester copies the image data
  through that class, and any other class would create a blank disk. To
  control where the root disk is stored, set the storage class parameters on
  the source image itself.

- `efi_boot` (bool) - Boot the build VM with UEFI firmware instead of BIOS.
  Defaults to `false`. This only affects the build VM: Harvester images carry
  no firmware setting, so VMs created from the output image must enable UEFI
  themselves.

- `secure_boot` (bool) - Enable UEFI secure boot (and the SMM feature it
  requires). Requires `efi_boot`. Defaults to `false`.

- `vtpm` (bool) - Attach an emulated, non-persistent TPM to the build VM.
  Defaults to `false`.

- `network_name` (string) - Name of the Harvester network attachment or leave
  empty to use the default pod network.

- `network_namespace` (string) - Namespace of the `NetworkAttachmentDefinition`
  when using a Multus network.

- `source_image_namespace` (string) - Namespace of the source
  `VirtualMachineImage`. Defaults to `namespace`.

- `output_image_name` (string) - Display name for the output
  `VirtualMachineImage`. Defaults to `"packer-<vm_name>"`.

- `output_image_namespace` (string) - Namespace for the output image. Defaults
  to `namespace`.

- `force_output_image` (bool) - Replace an existing image that has the same
  `output_image_name`. It is deleted after provisioning, right before the new
  image is exported: Harvester allows neither two images with the same display
  name nor renaming one, so the old image is lost if that export fails.
  `packer build -force` has the same effect. Without either, the build fails
  at the start when the name is taken. Defaults to `false`.

- `output_image_storage_class` (string) - Longhorn StorageClass the output
  image is based on. Harvester gives the storage class it creates for the
  image that class's parameters (`diskSelector`, `numberOfReplicas`, ...),
  which decide where VMs created from the image store their disks. Sets both
  `spec.targetStorageClassName` and the `harvesterhci.io/storageClassName`
  annotation. Defaults to the source image's StorageClass; Harvester uses its
  default StorageClass when neither is set.

- `output_image_storage_class_parameters` (map of strings) - Storage class
  parameters sent with the output image, e.g.
  `{ diskSelector = "vm-data", numberOfReplicas = "1" }`. Harvester replaces
  them with the parameters of the image's StorageClass when that class is a
  Longhorn one (the usual case): use `output_image_storage_class` instead.
  Defaults to the source image's storage class parameters.

- `wait_for_instance_timeout` (duration string) - Maximum time to wait for the
  VM to reach Running state. Defaults to `"10m"`.

- `shutdown_command` (string) - Shell command to run inside the guest to
  initiate shutdown. When omitted a graceful stop is issued via the API.

- `shutdown_timeout` (duration string) - Time to wait for the VM to stop.
  Defaults to `"5m"`.

All standard `ssh_*` and `winrm_*` communicator fields are also supported.

### Example Usage

```hcl
source "harvester-clone" "ubuntu" {
  harvester_url  = "https://192.168.1.100:6443"
  namespace      = "default"
  token          = var.harvester_token
  skip_tls_verify = true

  cpu_cores = 2
  memory_mb = 4096
  disk_size = "40Gi"

  source_image_name      = "ubuntu-22-04-base"
  source_image_namespace = "default"

  output_image_name = "ubuntu-22-04-nginx"

  communicator = "ssh"
  ssh_username = "ubuntu"
  ssh_private_key_file = "~/.ssh/id_rsa"
  ssh_timeout = "10m"
}

build {
  sources = ["source.harvester-clone.ubuntu"]

  provisioner "shell" {
    inline = [
      "sudo apt-get update",
      "sudo apt-get install -y nginx",
      "sudo systemctl enable nginx",
    ]
  }
}
```
