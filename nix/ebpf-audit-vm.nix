{ pkgs }:

let
  command = pkgs.writeShellScript "kaguya-audit-guest" ''
    export PATH=${pkgs.lib.makeBinPath (with pkgs; [
      bash bpftools coreutils gnugrep gnused kmod util-linux zip
    ])}
    audit_script=${../scripts/ebpf-audit.sh}
    source ${./ebpf-audit-guest.sh}
  '';
in
import ./ci-microvm.nix {
  inherit pkgs command;
  kernel = pkgs.linuxPackages_6_18.kernel;
}
