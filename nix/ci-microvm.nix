# Firecracker driver for CI jobs running inside a KVM-enabled build sandbox.
{ pkgs, kernel, command }:
let
  inherit (pkgs) lib;
  guest = import ./test-microvm-guest.nix {
    inherit pkgs kernel;
    init = ./ci-microvm-init.sh;
    rootModules = [ "virtio_mmio" "virtio_blk" "squashfs" "ext4" ];
  };
  entry = pkgs.writeShellScript "kaguya-ci-guest-entry" ''
    set -eu
    ${pkgs.coreutils}/bin/ln -s ${pkgs.coreutils}/bin/env /usr/bin/env
    ${pkgs.coreutils}/bin/ln -s ${kernel.modules}/lib/modules/${kernel.modDirVersion} /lib/modules/
    echo ${pkgs.kmod}/bin/modprobe > /proc/sys/kernel/modprobe
    exec ${command} "$@"
  '';
  closure = pkgs.closureInfo { rootPaths = [ entry ]; };
  store = pkgs.runCommand "kaguya-ci-store.squashfs" {
    nativeBuildInputs = [ pkgs.squashfsTools ];
  } ''
    mapfile -t paths < ${closure}/store-paths
    mksquashfs "''${paths[@]}" "$out" -noappend -no-progress -all-root -no-xattrs \
      -comp lz4 -processors "$NIX_BUILD_CORES" -p 'guest-entry s 0777 0 0 ${entry}'
  '';
  console = lib.optionalString pkgs.stdenv.hostPlatform.isAarch64 "keep_bootcon " + "console=ttyS0";
in
pkgs.writeShellScriptBin "kaguya-ci-microvm" ''
  set -euo pipefail
  export PATH=${lib.makeBinPath [ pkgs.coreutils pkgs.gawk ]}
  if (( $# < 1 || $# > 2 )) || ! [[ $1 =~ ^[a-zA-Z0-9_-]+$ ]]; then
    echo "Usage: kaguya-ci-microvm <suite> [input.ext4]" >&2
    exit 2
  fi
  work=$(mktemp -d)
  trap 'rm -rf -- "$work"' EXIT
  extra_drive=
  input=no
  if (( $# == 2 )); then
    ln -s "$(realpath -e -- "$2")" "$work/input.ext4"
    extra_drive=',{"drive_id":"input","path_on_host":"input.ext4","is_root_device":false,"is_read_only":true}'
    input=yes
  fi
  cd "$work"
  cat > config.json <<JSON
  {
    "boot-source": {
      "kernel_image_path": "${guest}/vmlinux",
      "initrd_path": "${guest}/base.cpio",
      "boot_args": "${console} reboot=k panic=1 pci=off loglevel=4 rdinit=/init kaguya_suite=$1 kaguya_input=$input"
    },
    "drives": [
      {"drive_id":"store","path_on_host":"${store}","is_root_device":true,"is_read_only":true}
      $extra_drive
    ],
    "network-interfaces": [],
    "machine-config": {"vcpu_count":2,"mem_size_mib":4096,"smt":false}
  }
  JSON
  timeout -k 5s 30m ${lib.getExe' pkgs.firecracker "firecracker"} \
    --no-api --level Error --config-file config.json </dev/null | awk '
      { print; fflush() }
      /^KAGUYA_CI_EXIT=/ { sub(/\r$/, ""); status=$0; count++ }
      END { exit !(count == 1 && status == "KAGUYA_CI_EXIT=0") }
    '
''
