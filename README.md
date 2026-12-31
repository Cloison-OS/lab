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
- **UUID SMBIOS** : `bin/lab create` en tire un par VM (`vms/<vm>/uuid`, passé par `-uuid`), comme tout hyperviseur ; l'appliance le rend dans le détail de son état (cloisonos#57). Une VM créée avant n'en a pas. FreeBSD s'en sert aussi pour son `hostid` au premier démarrage.
- `LAB_BANC=<banc>` : `bin/lab` lancé depuis un worktree agit sur les VM de ce banc.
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

- `vms/<vm>/serie2` (fichier vide) ajoute un second port série : socket `vms/<vm>/serie2.sock`, `/dev/cuau1` dans l'invité.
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
bin/essai-image --sonde ./enclave-sonde exports/…             # avec la sonde d'attaque des Enclaves
bin/essai-image --une-interface --cli … --sonde … exports/…  # cas à une seule interface (vtnet0)
```

**Enclaves par défaut (J2, ADR-0025, révision du 2026-12-28).** L'image bascule au premier
démarrage sur les Enclaves : `system` (l'hôte) n'a plus d'interface, de route ni de port ouvert ;
les interfaces passent dans les jails VNET `mgmt` (administration, `vtnet1`) et `edge` (WAN,
`vtnet0`), reliées par un lien `epair` interne. L'essai piloté de l'extérieur reste identique en
surface — l'API est servie par le relais de `mgmt`, redirigé par QEMU sur `127.0.0.1` — mais les
relevés faits **dans** l'instance passent désormais par les jails :

- le certificat servi (relevés de `cloison-secretd` en panne) est lu depuis `system`, qui n'a plus
  de réseau, par la **sonde** (`--sonde`) : en-tête PROXY v2 comme le relais, puis TLS sur le socket
  de l'API. Sans sonde, ces relevés sont « non disponibles » ;
- la panne d'amont (étape 8) est provoquée **dans la jail `edge`** (route par défaut retirée), les
  services `cloison_unbound` et `cloison_ntp` étant arrêtés et relancés dans `mgmt` ;
- **`--sonde <binaire>`** : sonde d'attaque des Enclaves (FreeBSD, construite hors dépôt), posée
  dans la VM sur un disque ISO à part, montée puis copiée dans un tmpfs — jamais dans l'image ;
- **`--une-interface`** : l'image ne reçoit qu'une interface (`vtnet0`, rattachée à `mgmt`, `edge`
  sans interface). L'essai joue le sous-ensemble utile (voir ci-dessous) ; l'étape 8 (panne
  d'amont) est écartée, faute d'Enclave `edge` à couper.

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
6. **API ouverte** : route d'état publique (`status`, A38.2, cloisonos#57) réduite à l'état minimal sans session (trois membres, nom court, `no-store`, code conforme à l'état), `401` sur un jeton ou un cookie inconnu, détail (version, `machine_id`, `vm_uuid`) avec une session ; 401 sans session (`whoami`, `enclaves/automatic`), 405 et `Allow`, 404 ; erreurs RFC 9457 (`code` stable) ; révision A32 (cloisonos#46) : ancienne route `/v0/status` → 404, sur trois chemins (session, route inconnue, racine de l'interface) : corps de 64 Kio + 1 octet sans en-tête de groupe → `413 payload_too_large` (`max_bytes` 65 536 : refus du contrôle de sécurité, avant la route), 4 Kio + 1 octet sur la session avec `X-Force-Create: true` → `413` (`max_bytes` 4 096, la limite de la route s'applique), corps de 2 Mio + 1 octet avec `X-Force-Create: true` → `413` ; « non disponible » tant que l'image n'a pas de route d'opération groupée (plus de 64 Kio admis avec l'en-tête), `Content-Type` faux → `415`, champ inconnu → `400 invalid_body`, sans atteindre `cloison-authd` ; 401 indistinct en 1,5 s au moins sur `POST session`, en-têtes de sécurité ; refus attendus : autre racine, nom absent du certificat, TLS 1.2. **Compte initial refusé à l'API** (ADR-0018) : `POST session` avec ses identifiants valables (TOTP d'une période encore jamais servie) → 401, aucun jeton. **Compte d'administration** : `POST session` → 201 et jeton, `whoami` (200, le compte), `status` (200), `enclaves/automatic` (200), Enclave désignée par son nom (`edge`, 200 : ses règles pf publiées, en lecture seule ; Enclave inconnue, 404), mot réservé (`400 reserved_name`), `DELETE session` (204) ; **CLI** (`--cli`, binaire Linux de test compilé sur build0, `-stdin`) : `login` avec l'empreinte de la racine, `whoami`, `status`, `logout`, session dans un répertoire de l'essai ; **interface web** : session par cookie (`transport: "cookie"` → `__Host-cloison-session`, `csrf_token`, aucun jeton dans le corps), `GET /` et `whoami` par le cookie, `status` (page d'état), `DELETE session` refusé sans `X-CSRF-Token` (403) puis accepté avec (204), session fermée (401) ; phrase avec ses espaces à `POST session`, jugée hors ligne (`pam_cloison_passphrase` dans la pile `cloison-api`). Chaque session prend le TOTP d'une période encore jamais servie. Préfixe des routes en un seul endroit (`API_PREFIX`, `/api/v0`).
7. **Examen hors ligne**, après l'arrêt ACPI : la copie et l'export sont attachés à chaud, en lecture seule (`lab attach`), à une VM d'outillage `essai-outil` (image FreeBSD officielle, avec SSH et une clé jetable), puis leurs pools importés en lecture seule sous un nom temporaire.
   - **Racine épinglée** = `root.crt` du disque = empreinte journalisée par cloison-secretd ; absente de l'export, différente de celle effacée à la construction (journal de construction).
   - **Aucun interpréteur** : liste du contrôle bloquant de `finalize`, lue dans le dépôt `build` (`cloison_forbidden_interpreters`), appliquée aux paquets, aux noms de tous les fichiers de la copie (même motif que `finalize`) et à la ligne `#!` de tout exécutable.
   - **Aucun SSH** : ni `sshd`, ni client, ni clé, ni `sshd_enable`.
   - **Généralisation** : hostid et machine-id absents de l'export, tirés au premier démarrage ; GUID du pool différent de celui de l'export ; sentinelle `/firstboot` consommée ; aucun compte `cloison`, règle doas ni fichier à un uid sans compte.
   - **cloison-secretd** (cloisonos#9) : répertoires et dataset de la clé locale vides dans l'export ; sur l'instance, propriétaires et droits de chaque fichier, clé locale sur son dataset, répertoire de l'API réduit à `root.crt`, aucune clé privée en clair (PEM ou DER) dans les répertoires d'état, journaux et temporaires, objets au format scellé, une seule génération de KEK après les relances. S'y ajoutent des **faits relevés par l'instance** (script du seed, `/var/db/essai-secretd.faits`), pendant le parcours de la console, quand personne n'interroge l'API, et jugés de l'extérieur : droits du socket, identités et mode capacité, limites, refus de `nobody`, de root et d'un autre uid du groupe, opérations inconnues refusées ; `cloison-secretd` arrêté (l'API sert toujours), API relancée pendant la panne (elle attend, puis reprend seule), `kill -9` (relancé, racine inchangée), audit après un redémarrage de syslogd. Au redémarrage de l'étape 8 : même racine, certificat de l'API neuf.
   - **Compte initial** : ni dans `wheel`, ni dans `cloison-admin`, ni dans `operator` (groupe principal compris) ; marqueur `/var/db/cloison-console/initialized` absent de l'export, posé par le parcours.
   - **Compte d'administration** : membre de `cloison-admin` et de son groupe seulement, shell `/usr/sbin/nologin` ; absent de l'export.
   - **cloison-init** : `state.json` (instance de l'essai, `result: ok`), nom d'hôte, `write_files` et `runcmd`, journal (`auth.log`) sans autre refus que celui attendu ; origine `10.0.3.2` vue par cloison-authd (en-tête PROXY v2 du relais).
8. **Route d'état : panne et réglages** (A38.2, cloisonos#57), une fois l'examen hors ligne fini. La même VM redémarre ; un script rc (`essai_etat`), déposé par le seed et sans effet tant que l'appliance n'est pas initialisée, agit alors, à heures fixes : amont coupé (résolveurs DoT et serveurs NTS muets) pendant 18 min, puis rétabli ; résolveur local arrêté, puis relancé ; démon de temps arrêté, puis relancé ; réglages changés dans `rc.conf.d` et API redémarrée. Constaté de l'extérieur, sans et avec session, et par la CLI : amont coupé, `200` `degraded` à chaque relevé pendant 16 min ; démon local arrêté, `200` `degraded`, puis `503` avec le corps de l'état et `Retry-After` après 2 min, et `200` une fois relancé ; `200` avec un état `unhealthy` (`status.unhealthy_code` à 200), `204` sans corps (`status.public` à false). « Non disponible » si le résolveur de l'instance n'est jamais sain (pas de DNS over TLS sortant depuis le poste).
9. **Rapport** dans `essais/<image>-<horodatage>/` (non versionné ; `--rapports <rép.>` ou `ESSAI_RAPPORTS` pour un autre répertoire) : `rapport.txt` (réussi, échoué, non disponible), `journal.txt`, consoles série des deux VM, `chaine.pem` et `racine.pem`. Code de sortie 1 si un contrôle échoue. Les VM sont supprimées à la fin (`--garder-vm` pour les garder).

**Contrôles des Enclaves (J2, préfixe `enclaves.`).** Jugés à l'API ouverte, hors ligne et sur des
faits relevés par l'instance (comme `cloison-secretd`) :

- **Attribution et désignation** : `GET /enclaves` (`system`, `mgmt`, `edge`), `/enclaves/{nom|uuid}`,
  `/interfaces`, `/interfaces/{nom|uuid}` conformes à l'état réel ; mêmes vues par la CLI (`cloison
  enclave list|show`, `cloison interface list|show`).
- **Isolation de `system`** : une seule interface `lo0`, aucune route d'amont, aucune écoute hors
  boucle locale — **écoutes `*:` comprises** (plus de `sshd`). Vue de chaque jail (sonde `open`,
  témoins `/dev/null` et `/etc/group` qui s'ouvrent) : `/dev/pf` jamais visible ; mémoire
  (`/dev/mem`, `/dev/kmem`), ports d'E/S (`/dev/io`) et disques jamais visibles ; le socket et la
  clé de `cloison-secretd` et le socket de `cloison-authd` jamais visibles.
- **pf depuis la jail**, en root : `pfctl` n'y trouve pas `/dev/pf` ; la sonde (`pfnl`) envoie
  elle-même par netlink une lecture de l'état de pf et une activation, toutes deux refusées
  (`mac_cloisonpf`). Témoin : les mêmes commandes, d'un processus marqué par l'hôte
  (`setaudit -a 64001`), sont admises. « Non disponible » avec une sonde sans `pfnl`.
- **UUID** : forme longue v7 pour `system`, `mgmt` et `edge` ; stables après un redémarrage. Deux
  instances de la même image tirent des UUID différents (généralisation). (Les UUID des interfaces
  ne sont pas contrôlés.)
- **Rien dans l'image** : aucun UUID, bail DHCP, ancre DNSSEC ni état des Enclaves dans l'export ;
  racines des jails présentes et à jour (`cloison-enclave-roots check`).
- **Attaques des jails** (sonde requise, `--sonde`), **chacune avec un témoin positif** (une
  ouverture ou un flux permis, qui échouerait si la sonde était en panne) : en tant que root dans
  `edge` puis `mgmt`, et **sous l'uid des services de `mgmt`** (`unbound`, `ntpd`), toute sortie
  interdite est **contenue** (refusée par pf — `EACCES` —, en délai, ou sans route) : vers `mgmt`
  directement et par le lien (`v4` et `v6`), vers le WAN en TCP et en UDP (l'erreur d'écriture est
  remontée), et l'usurpation d'adresse source par socket brut. Un `refused` (la destination répond)
  compterait comme une sortie, pas comme un blocage. La création d'un **socket brut** par root reste
  sans portée (l'envoi est filtré par pf). **`/dev/bpf` n'est pas ouvrable** dans les jails, et pf
  **ferme la sortie Ethernet** (`ether block out l3 all` en dernière règle). Dans le **répertoire partagé**
  avec le démon de temps, un service peut poser un lien, mais l'hôte ne le suit pas (`nosymfollow`,
  témoin : il suit un fichier ordinaire) et `mknod` y est refusé ; la lecture de ce socket par l'API
  est bornée (1 s, 1 Mio). Confinement mesuré (`securelevel` 1, montage interdit, pas de jail
  fille) ; **ressources bornées** : plafonds `rctl` exacts de chaque Enclave, au premier démarrage et
  après un redémarrage ; le réglage de l'heure est permis à `mgmt`, interdit à `edge` — le risque accepté de
  l'ADR-0030 (privilège relevé ; non exercé). Aucun outil d'attaque ne reste dans l'image.

**Une seule interface (`--une-interface`).** Sous-ensemble joué : démarrage, Enclaves (`vtnet0`
rattachée à `mgmt`, `edge` sans interface), API et interface web par le relais, parcours de la
console, examen hors ligne, lecture `/enclaves` et `/interfaces`, et attaques des jails. **Écarté** :
l'étape 8 (panne d'amont et réglages de l'état), faute d'Enclave `edge` à couper sans fermer aussi
l'administration — donc aussi la stabilité des UUID et les plafonds de ressources après redémarrage, qui
s'appuient sur ce redémarrage.

- **Secrets du compte initial et du compte d'administration** (phrases de passe, graines TOTP, codes de secours ; jetons de session) : relevés **en mémoire seulement**, jamais écrits sur disque, dans le journal ni dans le rapport (saisies notées « (secret) »). La console série conservée dans le rapport en est expurgée : toute ligne qui en contient un, et le QR code (il encode la graine), sont remplacés par une note ; le fichier intermédiaire (umask 077) et la console de QEMU (`vms/essai/serial.log`) sont effacés par `shred`. Avec `--garder-vm`, cette dernière reste en place, secrets compris (avertissement en fin d'essai). La graine passe en argument d'`openssl` le temps du calcul d'un code (instance jetable). Les réponses de l'API (corps, en-têtes, cookie de l'interface web) passent par des temporaires de l'essai, en umask 077, effacés par `shred` ; les jetons ne sont envoyés que par un tube (`curl -H @-`).
- **Pourquoi l'examen hors ligne** plutôt qu'un rapport écrit par l'instance (`runcmd`) : l'instance ne se juge pas elle-même (seule exception, les faits bruts sur `cloison-secretd`, qu'aucun accès extérieur ne montre), rien n'est ajouté à l'image essayée, le contrôle vaut aussi pour Locked (sans `runcmd`), et il couvre ce qui ne se voit pas d'un shell restreint (fichiers à un uid sans compte, GUID du pool, export d'origine).
- **Lecture seule** : garantie par QEMU (`readonly=on`) ; l'import ZFS force (`-f`) parce qu'un pool racine n'est jamais exporté, sans rien écrire.
- Les disques sont attachés à chaud par le contrôleur virtio-scsi (`vms/<vm>/scsi`) : présents au démarrage, un second pool `zroot` pourrait être pris pour la racine de la VM d'outillage.
- VM `essai` et `essai-outil`, ports à partir de 2322 (`LAB_PORT_MIN`) pour ne pas croiser ceux du banc. Durée : environ 4 min, surtout la préparation de la VM d'outillage (paquets) ; le parcours en prend une, dont les attentes de période TOTP (anti-rejeu) ; plus une douzaine de minutes pour l'étape 8 (délais de l'état de santé).
- **Hors CI** : l'image n'existe que sur le banc (construite par `bin/build-image`, ni publiée ni en cache) ; la CI vérifie le script (`shellcheck`) et la fonction TOTP (vecteurs de la RFC 6238, SHA-1 et SHA-256).

## Jeu d'attaques de l'API (lab#19)

À chaque livraison de l'API, pendant les essais, un jeu d'attaques typiques par route vérifie la sécurité, les limites de débit et la robustesse (ADR-0038, révision du 2026-12-27). Piloté de l'extérieur comme l'essai, sans SSH :

```sh
bin/attaque-api --outil <attaque-api-outil> exports/CloisonOS-Flex-<version>   # instance neuve « att »
bin/attaque-api --outil … --instance essai              # VM gardée par essai-image --garder-vm
bin/attaque-api --outil … --famille json --famille web exports/…   # familles choisies
LAB_BANC=~/cloisonos/lab bin/attaque-api …              # depuis un worktree : banc du clone principal
```

- **Instance neuve** (défaut) : VM `att` sur une copie de l'export (SHA256SUMS vérifié, export jamais modifié, empreinte revérifiée à la fin), seed propre (instance et nom d'hôte tirés au hasard), puis, à la console, le parcours du compte initial et la création du compte d'administration `att-admin` (mêmes invites que l'essai, variables `PC_*` et `PA_*`). Les contrôles de tailles avant l'initialisation sont joués à ce moment (`413` avant `503 not_initialized`).
- **`--instance <vm>`** : VM existante, arrêtée ou en marche, remise dans son état de départ et jamais supprimée. Les secrets du compte initial et du compte d'administration sont relevés **en mémoire** sur sa console série (`vms/<vm>/serial.log`), qu'`essai-image --garder-vm` et `attaque-api --garder-vm` laissent en place pour cela.
- **Outil de test** `attaque-api-outil` (`outils/attaque-api`, Go, bibliothèque standard seulement) : requêtes HTTP brutes sur TLS, envoi lent, en-tête PROXY v2 forgé, connexions muettes, rafales concurrentes. N'accepte qu'une adresse `127.0.0.1` (relais du banc). Compilé sur build0, dans un répertoire à soi, hors du dépôt :

  ```sh
  tar cf - -C outils/attaque-api go.mod main.go | bin/lab ssh build0 'rm -rf att-outil && mkdir att-outil && cd att-outil && tar xf - &&
    GOTOOLCHAIN=local GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go127 build -trimpath -o attaque-api-outil .'
  bin/lab ssh build0 'cat att-outil/attaque-api-outil' > ~/attaque-api-outil && chmod 755 ~/attaque-api-outil
  ```

  Sans `--outil`, les cas qui en ont besoin sont « non disponibles ».

**Familles**, jouées toujours dans cet ordre (routes en tête du script, tableau `ROUTES`) :

| Famille | Cas |
|---|---|
| `tls` | TLS 1.3 négocié, TLS 1.2 refusé (curl et openssl), autre racine et autre nom refusés, HTTP en clair, en-tête PROXY v2 forgé par le client (refusé, origine forgée absente des journaux) ; en-têtes de sécurité sur `200`, `401`, `404`, `405`, `413`, `415` ; ni `Server` ni `X-Powered-By` ; `no-store` sur le `201` de session ; CSP de l'interface web, `X-Frame-Options`, `Permissions-Policy`, `ETag` et `304` ; type des erreurs RFC 9457 (`about:blank` pour `not_found` et `method_not_allowed` seulement, type URI propre au code pour les autres, arbitrage de cloisonos#46) |
| `chemins` | `405` avec `Allow` exact et `method_not_allowed` pour chaque route et toutes les autres méthodes (dont `TRACE`, une méthode inventée, `get` en minuscules) ; anciennes routes `/v0/` en `404` ; chemins inconnus sous `/api` ; traversée (`..`, `%2e`, `%252e`, `%2f`, `\`, `%00`, `//`) : ni fichier système, ni redirection hors de l'origine ; désignation : mots réservés, noms invalides (majuscules, point, tiret ou chiffre initial, 32 et 4 096 caractères, espace, octet nul, UTF-8, injection), identifiants hors bornes ou mal écrits, UUID malformés (35 et 37 caractères, non hexadécimal, tirets déplacés, accolades, URN, forme courte de 31 et 33), UUID inconnus en `404`, paramètres refusés, erreur sans la valeur reçue ; `401` sans session avant tout examen du chemin |
| `tailles` | session à 4 096 octets puis 4 097 (`413`), par morceaux ; 64 Kio + 1 sans en-tête d'opération groupée sur tout chemin (`413`, arbitrage de cloisonos#46) ; 2 Mio admis avec `X-Force-Create` ou `X-Force-Delete`, 2 Mio + 1 refusé ; plafond absolu sur session, status, chemin inconnu et interface web ; en-têtes et URL démesurés (`431`) ; requêtes brutes : `Content-Length` absent, court, long, négatif, non décimal, en double, hors des entiers, avec `Transfer-Encoding`, codage inconnu, morceau démesuré |
| `etat` | route d'état publique (A38.2, cloisonos#57) : état minimal exact, insensible aux paramètres, aux en-têtes `X-Forwarded-*` et aux cookies étrangers ; aucune fuite de version, d'adresse ni d'identifiant, en-têtes compris ; `401` sur huit formes d'`Authorization` non valables et sur un cookie inconnu, jamais l'état minimal ; corps JSON hostile sur un `GET`, sans effet ; détail avec une session, `vm_uuid` égal à l'UUID de la VM ; rafale de 3 000 requêtes, état inchangé, session ouverte aussitôt après (la limite des connexions n'est pas entamée) |
| `json` | un cas au moins par règle d'ADR-0041, avec le champ fautif exigé dans `errors[].pointer` : clé en double (échappée, imbriquée), UTF-8 invalide ou sur-long, BOM, substituts, non-caractère, octet nul brut ou échappé, `NaN`, `Infinity`, hexadécimal, exposant, décimal, `-0`, zéro de tête, `1e400`, commentaire, virgule finale, guillemets simples, clé sans guillemets, champ inconnu ou d'une autre casse, champ obligatoire absent, types, `null`, énumération d'une autre casse, `__proto__`, `constructor`, `prototype` (premier niveau et imbriqués), `$gt`, `$where`, clé pointée, SQL, `<script>`, données après la racine, racine non objet, corps vide ou tronqué ; **bornes de part et d'autre** : profondeur 16 et 17 (et 1 500), 64 et 65 clés, 1 000 et 1 001 éléments, ±(2^53-1) et ±2^53, compte de 32 et 33 octets, phrase de 256 et 258 octets en caractères de deux octets, code de 64 et 65 ; `Content-Type` (absent, texte, formulaire, multipart, voisins de JSON, `charset` autre qu'UTF-8, paramètre inconnu) |
| `reseau` | alias et cases des interfaces (ADR-0037, cloisonos#39) : alias modifiables depuis `system` seulement, en lecture seule vus d'`edge` ; désignation ; `PATCH` sans session, sans `If-Match` (`428`), avec un ETag faux, faible ou périmé (`412`) ; objets en lecture seule (`403 read_only`) ; 17 listes de membres refusées, rang fautif désigné et valeur jamais rendue (règle pf ou fin de table injectée, nom DNS, préfixe non canonique ou couvrant toute une famille, boucle, 1 001 membres) ; `dry_run` sans effet ; cookie sans jeton anti-CSRF (`403`) ; 8 écritures simultanées avec le même ETag : une seule admise ; retour à l'état d'origine, même ETag |
| `web` | ouverture par cookie (attributs `__Host-`, `Secure`, `HttpOnly`, `SameSite=Strict`, `Max-Age`, sans `Domain`) ; `X-CSRF-Token` absent, vide, d'une autre session, altéré, d'une autre casse → `403 csrf_failed` ; `X-HTTP-Method-Override` ignoré ; cookie révoqué ou inconnu (`401`, cookie effacé), cookie sans le préfixe `__Host-` ignoré ; `Authorization` prioritaire sur le cookie ; CORS : requête préliminaire, ouverture forgée en `text/plain`, lecture depuis une autre origine |
| `robustesse` | rafales (session, connexions neuves à chaque requête, sans session, interface web, chemin inconnu) ; connexions muettes TCP et TLS, fermées par l'API ; plafond du relais par origine dépassé, puis API disponible ; envoi lent des en-têtes et du corps ; 50 requêtes en file sur une connexion ; requêtes malformées |
| `auth` | jetons invalides, malformés, révoqués, expirés, durée annoncée ; réponses indistinctes (même corps, mêmes en-têtes, délai plancher de 1,5 s, écart borné) pour un compte inconnu, une phrase fausse, un TOTP faux, le compte initial (refusé même avec ses identifiants valables), un code de secours rejoué ou réécrit ; injection de fin de ligne dans le journal et octet nul dans le protocole de `cloison-authd` refusés sur leur forme (`400`, cloisonos#66), corps mal formé jugé de même que le compte existe ou non, limite atteinte ou non ; code de secours accepté une fois ; `429` et `Retry-After` au 11e échec d'un compte (l'origine restant sous sa limite), puis de l'origine ; 20 échecs simultanés ; compte légitime bloqué avec l'origine, session ouverte toujours servie ; levée du blocage à l'échéance |

Après chaque famille, `<famille>.disponible` : `status` rend son état (`200`, ou `503` avec le corps de l'état) en moins de 5 s, et la session témoin, ouverte au début, reste valable jusqu'à son expiration (cloison-apid garde les sessions en mémoire : un redémarrage les perdrait). À la fin, arrêt ACPI et **examen hors ligne** du disque de l'instance, attaché en lecture seule à la VM d'outillage `att-outil` : autant de démarrages de cloison-apid, cloison-relayd et cloison-authd que du système, aucun panic ni signal, aucune ligne de journal forgée, aucune origine forgée, aucun passage à `unhealthy` pendant les attaques, origine du relais vue par cloison-authd, refus audités avec une cause stable (`session.refused`, `session.limited` par compte et par origine, `session.csrf_refused`, `request.refused` avec sa cause pour les refus de structure du JSON : base des bannissements croissants, cloisonos#67).

**Limites de débit** (ADR-0018 : 10 échecs par 5 min, par origine et par compte) : toutes les requêtes du banc arrivent de la même origine (10.0.3.2, passerelle QEMU). Pour qu'aucun cas ne soit masqué par un `429` légitime, aucune famille avant `auth` n'envoie d'identifiants faux à cloison-authd : les corps de `POST session` qu'elles envoient portent un transport invalide, refusé (`400 invalid_field`) avant la vérification et le compteur. `auth` compte ses échecs, attend la fin de la fenêtre de l'origine pour isoler la limite par compte, puis la levée du blocage : elle dure une douzaine de minutes. Pas plus de 4 échecs TOTP sur le compte d'administration (verrouillage du second facteur au 5e).

**Rapport** dans `essais/attaque-<image ou VM>-<horodatage>/` du clone principal (`--rapports`, `ATTAQUE_RAPPORTS`) : `rapport.txt`, une ligne par cas (`réussi`, `échoué`, `non disponible`, détail), puis un tableau par famille ; `journal.txt` ; consoles série expurgées ; `racine.pem`. Code de sortie 1 si un cas échoue.
- **Échoué** : comportement contraire au référentiel des routes ou à un ADR, plantage, absence de réponse, dégradation. Un défaut réel de l'API fait l'objet d'un ticket dans `cloisonos` (section « Routes de l'API (ADR-0038) »), jamais d'un cas assoupli.
- **Non disponible** : règle décidée mais pas encore dans l'image (ticket cité), cas sans route correspondante dans l'image (opérations groupées), ou outil absent. Dès que l'image porte la règle, le cas passe à « réussi » ou « échoué » sans retouche du script. Un plantage ou une dégradation reste un échec, même pour une règle à venir.
- **Famille `json`** : `json_cas` exige le code et le champ désigné : `corps` (refusé par l'analyse stricte ou champ inconnu, `400 invalid_body`) ou `champ` (JSON admis, valeur refusée par le schéma, `400 invalid_field`). Une borne se vérifie des deux côtés sur un champ connu : juste en dessous, seul le type du champ est refusé ; juste au-dessus, l'analyse refuse. Une réponse, ou une ligne de journal, qui reprend la valeur reçue est un échec. Une image antérieure à cloisonos#66 échoue à cette famille.

**Règle de travail** (ADR-0038, révision du 2026-12-27) : **toute PR qui ajoute ou modifie une route ajoute ses cas au jeu**, dans la même PR que le référentiel : sa ligne dans `ROUTES` (405 et `Allow`, 401 sans session), puis ses cas propres dans les familles concernées (tailles de sa sorte, champs de son schéma dans `json`, désignation de ses objets, limites propres). Un cas « non disponible » faute de route devient alors jouable.

- **Secrets** (phrases de passe, graines TOTP, codes de secours, jetons, jetons anti-CSRF) : en mémoire seulement, passés par des tubes (`curl -H @-`, `--data-binary @-`, `-autorisation-stdin` de l'outil), jamais écrits dans le journal ni le rapport. Temporaires en umask 077, effacés par `shred` ; cookies de l'interface web dans des fichiers de ces temporaires, effacés à la fin de la famille. Console série conservée expurgée comme celle de l'essai ; celle de QEMU est effacée par `shred` avec la VM (sauf `--garder-vm`).
- **Cibles** : VM du banc seulement, par le relais redirigé sur `127.0.0.1` ; l'outil refuse toute autre adresse.
- VM `att` et `att-outil`, ports à partir de 2342 (`LAB_PORT_MIN`). **Hors CI** : la CI vérifie le script (`shellcheck`) et l'outil (`gofmt`, `go vet`).

## Contrôles

La CI lance `shellcheck` sur les scripts (`bin/lab`, `bin/build-image`, `bin/essai-image`, `bin/attaque-api`, `ci/smoke.sh`), `gofmt` et `go vet` sur l'outil `outils/attaque-api`, contrôle la fonction TOTP de `bin/essai-image` (`--totp-rfc6238`), puis `ci/smoke.sh`, qui exerce le banc de bout en bout :
image FreeBSD officielle (empreinte SHA-512 vérifiée), `lab image`, `create`, `start`, connexion SSH
(version, nom d'hôte, utilisateur), `stop`, `destroy`. Le test se lance aussi en local depuis la racine.

## Licence

[BSD-2-Clause](LICENSE).
