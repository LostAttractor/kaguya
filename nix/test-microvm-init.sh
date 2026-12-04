#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
set -eu
export PATH=/bin

finish() {
    code=$?
    trap - EXIT
    printf '\nKAGUYA_TEST_EXIT=%s\n' "$code"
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

pattern=$(cat /test.run)
test -n "$pattern"
/main -test.v -test.timeout=5m "-test.run=$pattern"
