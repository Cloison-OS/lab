# Banc du client nomade Windows (client-windows#4, #6)

Objectif : essayer le client Windows de CloisonOS (pré-version `v0.0.1-rc.1` et suivantes) sur une **VM Windows dédiée**, face à strongSwan sur la VM `ike0` du lab. On essaie l'installation (`.msi` et `.zip`), l'import d'un profil, l'interface de phase zéro, puis la connexion en TCP (RFC 9329) et en UDP.

## Contenu

| Fichier | Rôle |
|---|---|
| `pki/autorite-banc.crt` | autorité de banc, ECDSA P-384, SHA-384, valable jusqu'au 22 décembre 2027 |
| `pki/ike0.crt` | passerelle `ike0.banc.cloisonos` (EKU serverAuth et IKE intermédiaire) |
| `pki/poste-vm.crt` | poste de test `poste-vm.banc.cloisonos` (EKU clientAuth) |
| `profils/banc-tcp/` | profil TCP : passerelle `ike0.banc.cloisonos`, port TCP 4500, réseau `192.168.99.0/24` |
| `profils/banc-udp/` | même profil en UDP (500 et 4500) |
| `swanctl.conf` | terminaison sur `ike0` : connexion `nomade`, pools IPv4 `10.99.1.0/24` et IPv6 `fd99:0:0:1::/64` |

Empreintes SHA-256 des certificats (forme DER) :
- autorité : `2b1fae0839d85ef27f94da27d8115eceb27e3a2a0db969ce2f6d5152c986c3ef`
- `ike0` : `77aaa751c625a64710af2b1eb1851f2046765d191db4bdf23b242dcbe9468177`
- `poste-vm` : `daa3c5bf885334aca2b9419a4c474e097d4677546f8fad918c51d8fd587134cf`

**Clés privées** (autorité, `ike0`, `poste-vm`) : hors dépôt, dans le gestionnaire de mots de passe du porteur. Ce sont des clés de banc uniquement, jamais utilisées en production.

Le profil TCP vise le port 4500 et non 443. QEMU sans privilège ne peut pas ouvrir un port inférieur à 1024 sur le poste. Le port 443 reste la valeur par défaut du client.

## Préparation de la passerelle (`ike0`)
1. `vms/ike0/hostfwd.edge` (hors versionnement) :
   - TCP : `tcp::4500-:4500` ;
   - UDP, pour le profil `banc-udp` seulement : `udp::500-:500` et `udp::4500-:4500`. Il faut aussi le réglage temporaire `sysctl net.ipv4.ip_unprivileged_port_start=500` dans WSL, et l'arrêt d'IKEEXT sur le poste (voir [ikev2-forticlient](../ikev2-forticlient/README.md)).
2. `lab start ike0`. strongSwan, `ipsec` et l'alias `192.168.99.1/32` sur `lo0` y sont déjà (banc lab#2).
3. Dans `/usr/local/etc/swanctl/` :
   - `x509ca/autorite-banc.crt` ;
   - `x509/ike0.crt` ;
   - `private/ike0.key` ;
   - [swanctl.conf](swanctl.conf) dans `conf.d/nomade.conf`.

   Retirer `conf.d/` du banc FortiClient, puis `swanctl --load-all`.
4. Relais TCP, construit sur `ike0` depuis helpers (`cloison_ikev2_tcpd`), avec la chaîne épinglée par `rust-toolchain.toml` (rustup du paquet `rustup-init`) :
   ```sh
   cargo build --locked --release && cargo test --locked --release
   doas install -m 555 target/release/cloison-ikev2-tcpd /usr/local/sbin/
   doas install -m 555 cloison_ikev2_tcpd.rc /usr/local/etc/rc.d/cloison_ikev2_tcpd
   doas sysrc cloison_ikev2_tcpd_enable=YES && doas service cloison_ikev2_tcpd start
   ```
   Le service [cloison_ikev2_tcpd.rc](cloison_ikev2_tcpd.rc) tourne sous `nobody`, est relancé par `daemon(8)` et journalise dans syslog.
5. **Pare-feu Hyper-V du poste** (mode réseau miroir de WSL) : l'entrée vers WSL est bloquée par défaut. En administrateur, sur le poste :
   ```powershell
   New-NetFirewallHyperVRule -Name CloisonBancTCP4500 -DisplayName 'CloisonOS banc client Windows (TCP 4500)' `
       -Direction Inbound -VMCreatorId '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}' -Protocol TCP -LocalPorts 4500 -Action Allow
   ```
   À retirer après le banc : `Remove-NetFirewallHyperVRule -Name CloisonBancTCP4500`.

État au 2026-12-22 : étapes 1 à 4 faites sur `ike0`. Le banc FortiClient y est archivé sous `/root/banc-forticlient-2026-12-21/`. Le relais est construit depuis helpers `a69ea03` avec rustc 1.100.1, et ses tests passent. Le binaire est PIE avec BIND_NOW. TCP 4500 répond depuis WSL et depuis `127.0.0.1` sous Windows. Depuis l'adresse LAN, il ne répond qu'une fois la règle de l'étape 5 posée.

## Préparation de la VM Windows
1. Fichier `hosts` (`C:\Windows\System32\drivers\etc\hosts`) : `<adresse LAN du poste qui héberge ike0>  ike0.banc.cloisonos`.
2. Télécharger la version, la vérifier (extrait PowerShell du README de client-windows), puis installer le `.msi`.
3. Copier `profils/banc-tcp` (et `banc-udp`), `pki/poste-vm.crt`, ainsi que la clé `poste-vm.key` tirée du gestionnaire de mots de passe. Puis, en administrateur :
   ```powershell
   & 'C:\Program Files\CloisonOS\tools\Import-CloisonProfile.ps1' -Source .\banc-tcp `
       -Certificate .\poste-vm.crt -Key .\poste-vm.key -User "$env:USERDOMAIN\$env:USERNAME"
   ```
   Effacer ensuite la copie de `poste-vm.key` : le profil importé garde la sienne, lisible par SYSTEM, les administrateurs et `-User` seulement.
4. Lancer « CloisonOS accès nomade » depuis le menu Démarrer, **sans élévation**, choisir `banc-tcp`, puis « Connecter ».

## À relever
- Côté poste :
  - journal de l'interface ;
  - `ipconfig /all` (interface Wintun : adresses IPv4 et IPv6, DNS) ;
  - `route print` (`192.168.99.0/24`) ;
  - `ping 192.168.99.1`.
- Côté `ike0` :
  - `swanctl --list-sas` : algorithmes négociés, adresses virtuelles attribuées ;
  - journal de charon et du relais.
- Installation et désinstallation :
  - service `cloison-nomade` ;
  - droits sur `%ProgramData%\CloisonOS` ;
  - raccourci du menu Démarrer ;
  - désinstallation propre, avec et sans `-RemoveData` pour le `.zip`.
