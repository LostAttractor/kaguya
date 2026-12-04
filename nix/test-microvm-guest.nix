{
  pkgs,
  kernel,
  init ? ./test-microvm-init.sh,
  rootModules ? [
    "nf_conntrack" "nft_chain_nat" "nft_nat" "nft_redir" "nft_ct"
    "br_netfilter" "veth" "8021q" "af_packet" "cls_bpf" "sch_ingress"
  ],
}:
let
  arm64 = pkgs.stdenv.hostPlatform.isAarch64;
  kernelCommand =
    if arm64 then ''cp ${kernel}/Image "$out/vmlinux"''
    else ''objcopy --strip-debug ${kernel.dev}/vmlinux "$out/vmlinux"'';
  modules = pkgs.makeModulesClosure {
    kernel = kernel.modules;
    firmware = pkgs.emptyDirectory;
    inherit rootModules;
  };
in
pkgs.runCommand "kaguya-test-microvm-guest-${kernel.modDirVersion}" {
  nativeBuildInputs = with pkgs; [ binutils cpio gzip xz zstd ];
} ''
  mkdir -p "$out" root/{bin,dev,etc,lib/modules,proc,run,sys,tmp}
  chmod 1777 root/tmp
  ${kernelCommand}
  install -m755 ${pkgs.pkgsStatic.busybox}/bin/busybox root/bin/busybox
  root/bin/busybox --list > applets
  for applet in sh mount insmod ip cat reboot; do
    grep -Fxq "$applet" applets
    ln -s busybox root/bin/"$applet"
  done
  install -m755 ${init} root/init
  printf '127.0.0.1 localhost\n::1 localhost\n' > root/etc/hosts

  # Keep kmod's dependency order. Built-in modules have no file to load.
  i=0
  if test -f ${modules}/insmod-list; then
    while IFS= read -r module; do
      printf -v dest 'root/lib/modules/%04d.ko' "$i"
      case "$module" in
        *.ko) cp "$module" "$dest" ;;
        *.ko.xz) xz -dc "$module" > "$dest" ;;
        *.ko.zst) zstd -dc "$module" > "$dest" ;;
        *.ko.gz) gzip -dc "$module" > "$dest" ;;
        *) echo "Unsupported kernel module $module" >&2; exit 1 ;;
      esac
      i=$((i+1))
    done < ${modules}/insmod-list
  fi
  cd root
  find . -exec touch -h -d @1 {} +
  find . -mindepth 1 -print0 | sort -z | cpio --null --reproducible --owner=0:0 -o -H newc > "$out/base.cpio"
''
