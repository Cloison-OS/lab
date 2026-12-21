# lab

Banc QEMU/KVM local pour préparer l'image CloisonOS Flex (ADR-0025) à partir de l'image FreeBSD `BASIC-CLOUDINIT` ZFS.

```sh
bin/lab image            # vérifie (SHA-512) et décompresse l'image de référence
bin/lab create flex0     # disque overlay 20G + UEFI + seed NoCloud
bin/lab start flex0
bin/lab console flex0    # port série, Ctrl-] pour quitter
bin/lab ssh flex0        # utilisateur cloison, clé ~/.ssh/cloisonos_lab_ecdsa521 (compte de service ECDSA P-521, ADR-0027)
curl -k https://127.0.0.1:8443/v0/status   # API par le relais L4 (port SSH + 6221 → 443 de l'invité)
bin/lab stop flex0
```

- Rang 0 `vtnet0` = edge (WAN, 10.0.2.0/24) ; rang 1 `vtnet1` = mgmt (10.0.3.0/24, SSH et HTTPS redirigés depuis 127.0.0.1 ; les connexions arrivent de la passerelle 10.0.3.2).
- Le seed est généré depuis `seed/user-data.tmpl` dans `vms/<vm>/seed/` ; le modifier puis `bin/lab seed <vm>`.
- `images/` et `vms/` ne sont pas versionnés.

## Contrôles

La CI lance `shellcheck` sur les scripts, puis `ci/smoke.sh`, qui exerce le banc de bout en bout :
image FreeBSD officielle (empreinte SHA-512 vérifiée), `lab image`, `create`, `start`, connexion SSH
(version, nom d'hôte, utilisateur), `stop`, `destroy`. Le test se lance aussi en local depuis la racine.
