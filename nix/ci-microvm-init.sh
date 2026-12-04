#!/bin/sh
set -eu
export PATH=/bin

finish() {
    code=$?
    trap - EXIT
    printf '\nKAGUYA_CI_EXIT=%s\n' "$code"
    reboot -f
}
trap finish EXIT

mount -t devtmpfs devtmpfs /dev
mount -t proc proc /proc
mount -t sysfs sysfs /sys
mount -t bpf bpf /sys/fs/bpf
mount -t tracefs tracefs /sys/kernel/tracing
mount -t cgroup2 cgroup2 /sys/fs/cgroup
for module in /lib/modules/*.ko; do
    if [ -f "$module" ]; then insmod "$module"; fi
done
ip link set lo up

busybox mkdir -p /dev/pts /dev/shm /nix/store /input /root /usr/bin /var
busybox ln -s /proc/self/fd /dev/fd
busybox ln -s /run /var/run
mount -t devpts devpts /dev/pts
mount -t tmpfs tmpfs /dev/shm
# Firecracker registers the root drive first. Wait for virtio-blk probing.
last=vda
if [ "${kaguya_input:-}" = yes ]; then last=vdb; fi
for _ in $(busybox seq 50); do
    [ -b "/dev/$last" ] && break
    busybox sleep 0.1
done
mount -t squashfs -o ro /dev/vda /nix/store
if [ "$last" = vdb ]; then mount -t ext4 -o ro,noload /dev/vdb /input; fi
export HOME=/root
/nix/store/guest-entry "${kaguya_suite:?missing suite on kernel command line}"
