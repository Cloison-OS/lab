# lab

Banc QEMU/KVM local pour préparer l'image CloisonOS Flex (ADR-0025) à partir de l'image FreeBSD `BASIC-CLOUDINIT` ZFS.

```sh
bin/lab image            # vérifie (SHA-512) et décompresse l'image de référence
bin/lab create flex0     # disque overlay 20G + UEFI + seed NoCloud
bin/lab start flex0
bin/lab console flex0    # port série, Ctrl-] pour quitter
bin/lab ssh flex0        # utilisateur cloison, clé ~/.ssh/cloisonos_lab_ecdsa521 (compte de service ECDSA P-521, ADR-0027)
curl -k https://127.0.0.1:8443/api/v0/status   # API par le relais L4 (port SSH + 6221 → 443 de l'invité)
bin/lab attach <vm> <qcow2> [id]   # disque à chaud, en lecture seule (vms/<vm>/scsi), retiré par lab detach
bin/lab screen flex0 /chemin/ecran.png   # capture de la console vidéo (vms/<vm>/video)
bin/lab key flex0 r ret                  # touches au clavier de la VM ; lab type flex0 <texte> : texte puis Entrée
bin/lab stop flex0
```

- Rang 0 `vtnet0` = edge (WAN, 10.0.2.0/24) ; rang 1 `vtnet1` = mgmt (10.0.3.0/24, SSH et HTTPS redirigés depuis 127.0.0.1 ; les connexions arrivent de la passerelle 10.0.3.2).
- Le seed est généré depuis `seed/user-data.tmpl` dans `vms/<vm>/seed/` ; le modifier puis `bin/lab seed <vm>`.
- `images/`, `vms/` et `exports/` ne sont pas versionnés.
- `bin/lab create` attribue un port SSH libre qui n'appartient à aucune autre VM du banc, même arrêtée.
- **Console vidéo**, facultative : sans fichier `vms/<vm>/video`, la VM n'a pas de carte graphique (`-vga none`), comme avant. Avec ce fichier (créé avant `lab start`), une carte VGA sans fenêtre (`-display none`), à l'adresse PCI fixe `00:0f.0`, hors des adresses automatiques : celles des autres cartes ne bougent pas, et les entrées de démarrage UEFI restent valables (une carte ajoutée à une adresse automatique décale les disques ; OVMF passe alors le démarrage réseau en tête). Le fichier peut donner une résolution préférée annoncée par EDID (`1024x768` : `vt` en 128 × 48). `lab screen` la capture en PNG (`screendump` du moniteur), `lab key` et `lab type` envoient des touches (`sendkey`, clavier QWERTY de QEMU). Sert à voir ce que montre la console `ttyv0` (QR code de l'enrôlement TOTP, cloisonos#17).

## Construction de l'image Flex (lab#9)

Une seule commande, sans étape manuelle, produit l'image exportée depuis une VM neuve :

```sh
bin/build-image [--version 0.0.1-rc.1] [--vhdx]
```

1. VM neuve `img0` depuis l'image FreeBSD officielle (`lab create`, seed NoCloud), attente de la fin de nuageinit ;
2. `helpers.yml` sur `build0` (démarré au besoin, puis arrêté s'il l'était) ;
3. `flex.yml` sur `img0`, inventaire `inventories/image` du dépôt `build` : `finalize` retire SSH, puis **généralise** l'image (build#25, voir ci-dessous), avec ses contrôles bloquants, et recopie enfin la racine généralisée sur le **disque de l'image** (build#33, build#34) : disque neuf `vms/img0/image.qcow2`, attaché à `img0` dès sa création (numéro de série `cloison-image`) ;
4. arrêt ACPI (`lab stop`), sans SSH ni compte ; un arrêt forcé fait échouer la construction ;
5. export du disque de l'image (`scripts/export-image.sh` du dépôt `build`) : qcow2 compressé, vhdx en option, manifeste de provenance, `SHA256SUMS`. Le disque de la construction (`disk.qcow2`) n'est pas exporté.

Résultat dans `exports/CloisonOS-Flex-<version>/`, avec le journal de construction (`-build.log`) et la console de `img0` (`-serial.log`). `img0` est ensuite supprimée (`--keep-vm` pour la garder) ; en cas d'échec, elle reste en place pour le diagnostic. Version par défaut : `0.0.0-banc.<AAAAMMJJhhmm>`.

- `bin/lab` attache les disques listés dans `vms/<vm>/disks.extra` (« `<numéro de série> <chemin> [ro]` »), après les autres périphériques : la VM démarre toujours sur `disk.qcow2`.
- Les dépôts `lab`, `build`, `cloisonos` et `helpers` doivent être sans modification locale (`--allow-dirty` pour passer outre, marqué dans le manifeste). Chemins : `CLOISON_BUILD` (défaut `~/cloisonos/github/build`), `CLOISON_CLOISONOS`, `CLOISON_HELPERS`.
- `flex0` n'est pas touchée : le banc de développement garde son inventaire et sshd.

### Généralisation (build#25)

Rien de propre à `img0` ne part dans l'image : le détail est dans le README Ansible du dépôt `build` (« Généralisation de l'image exportée »).

- **Effacé** : hostid et machine-id, graines d'entropie, baux DHCP, journaux, historiques, temporaires, enrôlements TOTP, nom `img0`, et en toute fin le compte `cloison` de la construction (règle doas, groupe, répertoire).
- **Régénéré au premier démarrage de l'instance** (sentinelle `/firstboot`) : hostid et hostuuid (UUID SMBIOS de l'hyperviseur s'il est valable, sinon tirage aléatoire), GUID du pool `zroot` (`zpoolreguid`), graine d'entropie, certificat et autorité de l'API, nom d'hôte et réseau (cloison-init, depuis le datasource).
- **Dernier arrêt** : l'écriture de la graine d'entropie et l'enregistrement d'arrêt de `utx` sont coupés pour cet arrêt seulement, puis rétablis au premier démarrage (`cloison_firstboot`). syslogd et cron sont arrêtés avant.
- **Disque de l'image** (build#33, build#34) : nouvelle table GPT et nouveau pool, où seuls les blocs vivants de la racine généralisée sont écrits (`zfs send -R | zfs receive`). Rien de l'espace libre du disque de la construction ne part : ni le TRIM, ni `zpool initialize`, ni un fichier de zéros saturant le pool ne l'effaçaient entièrement (deux fragments de `/var/log/messages` du premier démarrage d'`img0` restaient, voir le README Ansible du dépôt `build`). GUID du disque, des partitions, du vdev et des jeux de données propres à chaque construction, historique du pool réduit à la recopie, aucune date de TRIM, swap jamais écrite, jeux de données en lz4, restes inertes retirés (catalogues pkg, arbre d'`etcupdate`) ; GUID du pool propre à chaque instance (`zpoolreguid`).
- **Nom d'hôte** : celui du datasource, sinon `cloisonos` (cloison-init, cloisonos#49).
- **Swap** : chiffrée par `geli onetime` (clé éphémère, AES-256 en XTS), aucun vidage noyau sur disque (rôle `hardening`, build#35).
- **Entropie sur le banc** : `bin/lab` fournit virtio-rng (`/dev/urandom` de l'hôte) et `-cpu host` (RDRAND/RDSEED), OVMF la graine UEFI. Ailleurs, la qualité de l'amorçage du premier démarrage dépend de ce que l'hyperviseur expose.
- Essayer une instance : `bin/essai-image` (voir « Essai d'une image exportée » ci-dessous). Sans SSH ni compte dans l'image, elle se pilote par la console série, et par `runcmd` du seed (Flex : sortie dans `/var/log/cloison-init-output.log`).
- **Rien n'est signé ni publié par le banc.** La signature est faite hors ligne par le porteur, avec sa clé : `sh scripts/sign-image.sh exports/CloisonOS-Flex-<version> <certificat.crt> <clé.key>` depuis le dépôt `build` (voir son README).

## Essai d'une image exportée (lab#10)

Essai J0 d'une copie neuve, piloté de l'extérieur (console série, API), sans SSH :

```sh
bin/essai-image exports/CloisonOS-Flex-<version>      # ou le chemin du qcow2
bin/essai-image --exiger-signature --garder-vm exports/CloisonOS-Flex-<version>
bin/essai-image --rapports ~/cloisonos/lab/essais exports/…   # rapport hors du banc courant (worktree)
bin/essai-image --cli ./cloison-linux-e2e exports/…           # avec la CLI (binaire de test, étiquette e2e)
```

1. **Intégrité** : `SHA256SUMS` vérifié ; `SHA256SUMS.p7s` vérifiée si elle est là, avec le certificat épinglé dans le README du dépôt `build` (sinon « image NON SIGNÉE », non bloquant sans `--exiger-signature`). L'export n'est jamais modifié : la VM tourne sur une copie, l'examen l'attache en lecture seule, son empreinte est revérifiée à la fin.
2. **Premier démarrage** : VM `essai` sur la copie, seed NoCloud propre à l'essai (`instance-id` et nom d'hôte tirés au hasard, `write_files` et `runcmd` témoins, `ssh_pwauth` refusé à dessein). Écran final (nom d'hôte du seed, adresse de mgmt), refus de cloison-init sur la console, puis **accueil du parcours** : l'appliance neuve n'est pas initialisée, cloison-console remplace getty (une invite `login:` d'emblée est un échec).
3. **Aucun SSH** : aucune bannière sur le 22 de mgmt redirigé par QEMU ; la même sonde voit celle de la VM d'outillage (témoin).
4. **API avant le parcours**, à travers le relais : chaîne présentée (feuille, intermédiaire, racine), racine auto-signée retenue, `curl --cacert` sur cette seule racine, nom vérifié. **API fermée** : `GET status` et `POST session` reçoivent `503 not_initialized`, erreur RFC 9457 (`application/problem+json`, `code`), `Retry-After`. **Interface web** (A37) : `GET /` doit être servi (200, HTML, CSP `default-src 'none'` sans `unsafe-inline` ni `unsafe-eval`) même avant l'initialisation. Jugé sur la réponse : l'interface est toujours embarquée dans `cloison-apid` depuis cloisonos#48 (plus d'option `-web`).
5. **Compte initial à la console** (cloisonos#17, B29), piloté par les invites du tableau « Pilotage par un automate » du README du dépôt `cloisonos` (variables `PC_*` en tête du script) :

   | Invite attendue | Réponse de l'essai |
   |---|---|
   | `Entrée pour commencer.` | Entrée |
   | `  Phrase de passe : xxxxx xxxxx xxxxx xxxxx xxxxx xxxxx` | relevée, forme contrôlée (6 × 5 lettres de `bcdefghjknprstuvx`) |
   | `Saisissez-la pour confirmer` | la phrase **avec ses espaces d'origine** (helpers#16) ; si la console les refuse (`espaces mal placés`, image antérieure), « non disponible » et saisie sans espaces |
   | `Entrée pour afficher le QR code.` | Entrée |
   | `QR code : scanner, puis Entrée (base32 ensuite)` | Entrée |
   | `  Secret      : <base32>`, `Algorithme  : SHA256, 6 chiffres, 30 s` | graine relevée |
   | `Premier code pour activer : ` | TOTP calculé depuis la graine (`totp`, HMAC-SHA-256) |
   | `   1.  xxxx xxxx xxxx xxxx` … `  10.` | 10 codes de secours relevés, forme contrôlée |
   | `Entrée une fois les codes conservés hors ligne.` | Entrée |
   | `Étape 4/4 : appliance initialisée, API ouverte.` | empreinte affichée = racine présentée par l'API |
   | `Entrée pour revenir à l'invite de connexion.` | Entrée |
   | `login: ` (bannière `(<nom d'hôte>) (ttyu0)`) | `cloisonos`, puis la phrase à `Password:` |
   | `TOTP code (numeric keypad) or recovery code: ` | TOTP d'une période suivante (anti-rejeu) |
   | `Choix : ` | `1` (État : initialisée, compte initial, socket de l'API), puis `q` |

   Puis deux connexions avec le même **code de secours** : accepté la première fois (`Recovery code accepted; 9 left.`), refusé la seconde (`Login incorrect`). Enfin une connexion avec la phrase **et ses espaces** : jugée après l'examen hors ligne, réussie si l'image a `pam_cloison_passphrase` dans la pile `login`, « non disponible » sinon (helpers#16).

   **Compte d'administration** (cloisonos#23), depuis le menu du compte initial (variables `PA_*`) : entrée `2. Créer un compte d'administration` (absente : « non disponible », image antérieure), `root` puis `daemon` refusés à l'invite `Nom du compte (`, puis `essai-admin` ; même parcours que le compte initial (phrase confirmée avec ses espaces, QR code, graine, premier code, codes de secours, tous relevés en mémoire), écran final `compte d'administration « essai-admin » ouvert.` avec l'adresse d'administration et l'empreinte de la racine présentée par l'API, puis `Entrée pour revenir au menu.` La sortie de la console contient des effacements d'écran et les couleurs du QR code : elle est lue débarrassée de ses séquences d'échappement, et chaque valeur n'est relevée qu'une fois la ligne suivante affichée. Les saisies partent un caractère toutes les 20 ms : envoyée d'un bloc, une saisie de plus d'une quinzaine d'octets perd des caractères sur le port série de l'invité, fin de ligne comprise (la phrase de passe en compte 30). Les invites de connexion et du menu sont attendues en début de ligne : syslogd écrit les alertes sur la console, parfois à leur suite.
6. **API ouverte** : 401 sans session (`status`, `whoami`, `enclaves/automatic`), 405 et `Allow`, 404 ; erreurs RFC 9457 (`code` stable) ; révision A32 (cloisonos#46) : ancienne route `/v0/status` → 404, sur trois chemins (session, route inconnue, racine de l'interface) : corps de 64 Kio + 1 octet sans en-tête de groupe → `413 payload_too_large` (`max_bytes` 65 536 : refus du contrôle de sécurité, avant la route), 4 Kio + 1 octet sur la session avec `X-Force-Create: true` → `413` (`max_bytes` 4 096, la limite de la route s'applique), corps de 2 Mio + 1 octet avec `X-Force-Create: true` → `413` ; « non disponible » tant que l'image n'a pas de route d'opération groupée (plus de 64 Kio admis avec l'en-tête), `Content-Type` faux → `415`, champ inconnu → `400 invalid_body`, sans atteindre `cloison-authd` ; 401 indistinct en 1,5 s au moins sur `POST session`, en-têtes de sécurité ; refus attendus : autre racine, nom absent du certificat, TLS 1.2. **Compte initial refusé à l'API** (ADR-0018) : `POST session` avec ses identifiants valables (TOTP d'une période encore jamais servie) → 401, aucun jeton. **Compte d'administration** : `POST session` → 201 et jeton, `whoami` (200, le compte), `status` (200), `enclaves/automatic` (200), Enclave désignée par son nom (`edge`, 404 sans tunnel), mot réservé (`400 reserved_name`), `DELETE session` (204) ; **CLI** (`--cli`, binaire Linux de test compilé sur build0, `-stdin`) : `login` avec l'empreinte de la racine, `whoami`, `status`, `logout`, session dans un répertoire de l'essai ; **interface web** : session par cookie (`transport: "cookie"` → `__Host-cloison-session`, `csrf_token`, aucun jeton dans le corps), `GET /` et `whoami` par le cookie, `status` (page d'état), `DELETE session` refusé sans `X-CSRF-Token` (403) puis accepté avec (204), session fermée (401) ; phrase avec ses espaces à `POST session`, jugée hors ligne (`pam_cloison_passphrase` dans la pile `cloison-api`). Chaque session prend le TOTP d'une période encore jamais servie. Préfixe des routes en un seul endroit (`API_PREFIX`, `/api/v0`).
7. **Examen hors ligne**, après l'arrêt ACPI : la copie et l'export sont attachés à chaud, en lecture seule (`lab attach`), à une VM d'outillage `essai-outil` (image FreeBSD officielle, avec SSH et une clé jetable), puis leurs pools importés en lecture seule sous un nom temporaire.
   - **Racine épinglée** = `root.crt` du disque = empreinte journalisée par cloison-apid ; absente de l'export, différente de celle effacée à la construction (journal de construction).
   - **Aucun interpréteur** : liste du contrôle bloquant de `finalize`, lue dans le dépôt `build` (`cloison_forbidden_interpreters`), appliquée aux paquets, aux noms de tous les fichiers de la copie (même motif que `finalize`) et à la ligne `#!` de tout exécutable.
   - **Aucun SSH** : ni `sshd`, ni client, ni clé, ni `sshd_enable`.
   - **Généralisation** : hostid et machine-id absents de l'export, tirés au premier démarrage ; GUID du pool différent de celui de l'export ; sentinelle `/firstboot` consommée ; aucun compte `cloison`, règle doas ni fichier à un uid sans compte.
   - **Compte initial** : ni dans `wheel`, ni dans `cloison-admin`, ni dans `operator` (groupe principal compris) ; marqueur `/var/db/cloison-console/initialized` absent de l'export, posé par le parcours.
   - **Compte d'administration** : membre de `cloison-admin` et de son groupe seulement, shell `/usr/sbin/nologin` ; absent de l'export.
   - **cloison-init** : `state.json` (instance de l'essai, `result: ok`), nom d'hôte, `write_files` et `runcmd`, journal (`auth.log`) sans autre refus que celui attendu ; origine `10.0.3.2` vue par cloison-authd (en-tête PROXY v2 du relais).
8. **Rapport** dans `essais/<image>-<horodatage>/` (non versionné ; `--rapports <rép.>` ou `ESSAI_RAPPORTS` pour un autre répertoire) : `rapport.txt` (réussi, échoué, non disponible), `journal.txt`, consoles série des deux VM, `chaine.pem` et `racine.pem`. Code de sortie 1 si un contrôle échoue. Les VM sont supprimées à la fin (`--garder-vm` pour les garder).

- **Secrets du compte initial et du compte d'administration** (phrases de passe, graines TOTP, codes de secours ; jetons de session) : relevés **en mémoire seulement**, jamais écrits sur disque, dans le journal ni dans le rapport (saisies notées « (secret) »). La console série conservée dans le rapport en est expurgée : toute ligne qui en contient un, et le QR code (il encode la graine), sont remplacés par une note ; le fichier intermédiaire (umask 077) et la console de QEMU (`vms/essai/serial.log`) sont effacés par `shred`. Avec `--garder-vm`, cette dernière reste en place, secrets compris (avertissement en fin d'essai). La graine passe en argument d'`openssl` le temps du calcul d'un code (instance jetable). Les réponses de l'API (corps, en-têtes, cookie de l'interface web) passent par des temporaires de l'essai, en umask 077, effacés par `shred` ; les jetons ne sont envoyés que par un tube (`curl -H @-`).
- **Pourquoi l'examen hors ligne** plutôt qu'un rapport écrit par l'instance (`runcmd`) : l'instance ne se juge pas elle-même, rien n'est ajouté à l'image essayée, le contrôle vaut aussi pour Locked (sans `runcmd`), et il couvre ce qui ne se voit pas d'un shell restreint (fichiers à un uid sans compte, GUID du pool, export d'origine).
- **Lecture seule** : garantie par QEMU (`readonly=on`) ; l'import ZFS force (`-f`) parce qu'un pool racine n'est jamais exporté, sans rien écrire.
- Les disques sont attachés à chaud par le contrôleur virtio-scsi (`vms/<vm>/scsi`) : présents au démarrage, un second pool `zroot` pourrait être pris pour la racine de la VM d'outillage.
- VM `essai` et `essai-outil`, ports à partir de 2322 (`LAB_PORT_MIN`) pour ne pas croiser ceux du banc. Durée : environ 4 min, surtout la préparation de la VM d'outillage (paquets) ; le parcours en prend une, dont les attentes de période TOTP (anti-rejeu).
- **Hors CI** : l'image n'existe que sur le banc (construite par `bin/build-image`, ni publiée ni en cache) ; la CI vérifie le script (`shellcheck`) et la fonction TOTP (vecteurs de la RFC 6238, SHA-1 et SHA-256).

## Contrôles

La CI lance `shellcheck` sur les scripts (`bin/lab`, `bin/build-image`, `bin/essai-image`, `ci/smoke.sh`), contrôle la fonction TOTP de `bin/essai-image` (`--totp-rfc6238`), puis `ci/smoke.sh`, qui exerce le banc de bout en bout :
image FreeBSD officielle (empreinte SHA-512 vérifiée), `lab image`, `create`, `start`, connexion SSH
(version, nom d'hôte, utilisateur), `stop`, `destroy`. Le test se lance aussi en local depuis la racine.
