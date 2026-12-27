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
- `images/`, `vms/` et `exports/` ne sont pas versionnés.
- `bin/lab create` attribue un port SSH libre qui n'appartient à aucune autre VM du banc, même arrêtée.

## Construction de l'image Flex (lab#9)

Une seule commande, sans étape manuelle, produit l'image exportée depuis une VM neuve :

```sh
bin/build-image [--version 0.0.1-rc.1] [--vhdx]
```

1. VM neuve `img0` depuis l'image FreeBSD officielle (`lab create`, seed NoCloud), attente de la fin de nuageinit ;
2. `helpers.yml` sur `build0` (démarré au besoin, puis arrêté s'il l'était) ;
3. `flex.yml` sur `img0`, inventaire `inventories/image` du dépôt `build` : `finalize` retire SSH, puis **généralise** l'image (build#25, voir ci-dessous), avec ses contrôles bloquants ;
4. arrêt ACPI (`lab stop`), sans SSH ni compte ; un arrêt forcé fait échouer la construction ;
5. export (`scripts/export-image.sh` du dépôt `build`) : qcow2 compressé et aplati, vhdx en option, manifeste de provenance, `SHA256SUMS`.

Résultat dans `exports/CloisonOS-Flex-<version>/`, avec le journal de construction (`-build.log`) et la console de `img0` (`-serial.log`). `img0` est ensuite supprimée (`--keep-vm` pour la garder) ; en cas d'échec, elle reste en place pour le diagnostic. Version par défaut : `0.0.0-banc.<AAAAMMJJhhmm>`.

- Les dépôts `lab`, `build`, `cloisonos` et `helpers` doivent être sans modification locale (`--allow-dirty` pour passer outre, marqué dans le manifeste). Chemins : `CLOISON_BUILD` (défaut `~/cloisonos/github/build`), `CLOISON_CLOISONOS`, `CLOISON_HELPERS`.
- `flex0` n'est pas touchée : le banc de développement garde son inventaire et sshd.

### Généralisation (build#25)

Rien de propre à `img0` ne part dans l'image : le détail est dans le README Ansible du dépôt `build` (« Généralisation de l'image exportée »).

- **Effacé** : hostid et machine-id, graines d'entropie, baux DHCP, journaux, historiques, temporaires, enrôlements TOTP, nom `img0`, et en toute fin le compte `cloison` de la construction (règle doas, groupe, répertoire).
- **Régénéré au premier démarrage de l'instance** (sentinelle `/firstboot`) : hostid et hostuuid (UUID SMBIOS de l'hyperviseur s'il est valable, sinon tirage aléatoire), GUID du pool `zroot` (`zpoolreguid`), graine d'entropie, certificat et autorité de l'API, nom d'hôte et réseau (cloison-init, depuis le datasource).
- **Dernier arrêt** : l'écriture de la graine d'entropie et l'enregistrement d'arrêt de `utx` sont coupés pour cet arrêt seulement, puis rétablis au premier démarrage (`cloison_firstboot`). syslogd et cron sont arrêtés avant.
- **Blocs libres** : avant l'arrêt, swap et espace libre du pool mis à zéro (`dd`, fichier de zéros jusqu'à saturation du pool, `zpool initialize` à la valeur 0), puis rendus au disque (`trim`, `zpool trim -w`). Le TRIM seul, puis `zpool initialize` seul, laissaient des restes : QEMU ne libère que des clusters qcow2 entiers, et `zpool initialize` saute des plages libres. `bin/lab` passe `discard=unmap` au disque virtio : les blocs libérés quittent le qcow2 et l'export ne les emporte pas.
- **Entropie sur le banc** : `bin/lab` fournit virtio-rng (`/dev/urandom` de l'hôte) et `-cpu host` (RDRAND/RDSEED), OVMF la graine UEFI. Ailleurs, la qualité de l'amorçage du premier démarrage dépend de ce que l'hyperviseur expose.
- Essayer une instance : copier le qcow2 exporté sur le disque d'une VM jetable (`lab create`, puis remplacer `vms/<vm>/disk.qcow2`). Sans SSH ni compte dans l'image, elle se pilote par la console série, et par `runcmd` du seed (Flex : sortie dans `/var/log/cloison-init-output.log`).
- **Rien n'est signé ni publié par le banc.** La signature est faite hors ligne par le porteur, avec sa clé : `sh scripts/sign-image.sh exports/CloisonOS-Flex-<version> <certificat.crt> <clé.key>` depuis le dépôt `build` (voir son README).

## Contrôles

La CI lance `shellcheck` sur les scripts (`bin/lab`, `bin/build-image`, `ci/smoke.sh`), puis `ci/smoke.sh`, qui exerce le banc de bout en bout :
image FreeBSD officielle (empreinte SHA-512 vérifiée), `lab image`, `create`, `start`, connexion SSH
(version, nom d'hôte, utilisateur), `stop`, `destroy`. Le test se lance aussi en local depuis la racine.
