#!/bin/bash
# SPDX-License-Identifier: BSD-2-Clause
#
# Test de bout en bout du banc : image FreeBSD officielle (empreinte SHA-512 vérifiée),
# puis bin/lab image, create, start, ssh, attach et detach (disque à chaud en lecture seule),
# stop, destroy. Clé SSH jetable (ECDSA P-521).
# Usage : ci/smoke.sh (depuis la racine du dépôt ; KVM, QEMU, OVMF, xorriso, socat requis).
set -euo pipefail
cd "$(dirname "$0")/.."

REL=15.2-RELEASE
IMG=FreeBSD-$REL-amd64-BASIC-CLOUDINIT-zfs.qcow2.xz
# Empreinte publiée dans CHECKSUM.SHA512 de download.freebsd.org (VM-IMAGES/$REL/amd64).
SHA512=706ddaeb0cf2d9dfad789b484e33d02a4769beff73b9ebbc047bdf3e31d57b5caef9a03fa366972602d44c0fa3526c07f9544136b4662ac41a94c0aa9047b006
URL=https://download.freebsd.org/releases/VM-IMAGES/$REL/amd64/Latest/$IMG
VM=ci-smoke

mkdir -p images
if [ ! -f "images/$IMG" ] || ! echo "$SHA512  images/$IMG" | sha512sum -c --status - >/dev/null 2>&1; then
  echo "== Téléchargement de $IMG"
  curl -fsSL --proto '=https' --tlsv1.2 -o "images/$IMG" "$URL"
fi
[ -f images/CHECKSUM.SHA512 ] || printf 'SHA512 (%s) = %s\n' "$IMG" "$SHA512" > images/CHECKSUM.SHA512

key_dir=$(mktemp -d)
export LAB_SSH_KEY=$key_dir/key
ssh-keygen -q -t ecdsa -b 521 -N '' -f "$LAB_SSH_KEY"

# shellcheck disable=SC2317,SC2329  # appelée par trap EXIT
cleanup() {
  local rc=$?
  if [ "$rc" != 0 ] && [ -f "vms/$VM/serial.log" ]; then
    echo "== Console série (fin)"; tail -c 4000 "vms/$VM/serial.log" | tr -d '\033' || true
  fi
  bin/lab destroy "$VM" >/dev/null 2>&1 || true
  rm -rf "$key_dir"
  exit "$rc"
}
trap cleanup EXIT

echo "== lab image"; bin/lab image
echo "== lab create"; bin/lab create "$VM" 10G
: > "vms/$VM/scsi"   # contrôleur virtio-scsi, pour lab attach
echo "== lab start"; bin/lab start "$VM"

lab_ssh() { timeout 60 bin/lab ssh "$VM" "$@" </dev/null 2>/dev/null; }
i=0
until lab_ssh true; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || { echo "ÉCHEC : SSH injoignable après 10 min"; exit 1; }
  sleep 10
done
echo "== SSH disponible après environ $((i * 10)) s"

fail=0
check() { if [ "$2" = "$3" ]; then echo "   $1 : $2"; else echo "ÉCHEC : $1 : « $2 », attendu « $3 »"; fail=1; fi; }
check "version" "$(lab_ssh freebsd-version -u)" "$REL"
check "nom d'hôte" "$(lab_ssh hostname)" "$VM"
check "utilisateur" "$(lab_ssh id -un)" "cloison"
check "statut" "$(bin/lab list | awk -v v="$VM" '$1 == v { print $2 }')" "marche"

# Disque attaché à chaud, en lecture seule : la référence FreeBSD, vue par son numéro de série.
disque() { lab_ssh "geom disk list" | awk '$1 == "ident:" { print $2 }' | grep -cx ref || true; }
echo "== lab attach"; bin/lab attach "$VM" "images/${IMG%.xz}" ref
sleep 3
check "disque attaché" "$(disque)" 1
echo "== lab detach"; bin/lab detach "$VM" ref
sleep 3
check "disque retiré" "$(disque)" 0

echo "== lab stop"; bin/lab stop "$VM"
check "arrêt" "$(bin/lab list | awk -v v="$VM" '$1 == v { print $2 }')" "arrêt"
[ "$fail" = 0 ] && echo "== Banc conforme"
exit "$fail"
