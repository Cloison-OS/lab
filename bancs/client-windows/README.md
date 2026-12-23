# Banc du client nomade Windows (client-windows#4, #6)

Objectif : essayer le client Windows de CloisonOS (pré-version `v0.0.1-rc.1` et suivantes) sur une **VM Windows dédiée**, face à strongSwan sur la VM `ike0` du lab. On essaie l'installation (`.msi` et `.zip`), l'import d'un profil, l'interface de phase zéro, puis la connexion en TCP (RFC 9329) et en UDP.

## Contenu

| Fichier | Rôle |
|---|---|
| `pki/autorite-banc.crt` | autorité de banc, ECDSA P-384, SHA-384, valable jusqu'au 22 décembre 2027 |
| `pki/ike0.crt` | passerelle `ike0.banc.cloisonos` (EKU serverAuth et IKE intermédiaire) |
| `pki/poste-vm.crt` | poste de test `poste-vm.banc.cloisonos` (EKU clientAuth) |
| `profils/banc-tcp/` | profil TCP : passerelle `ike0.banc.cloisonos`, port TCP 14450, réseau `192.168.99.0/24` |
| `profils/banc-udp/` | même profil en UDP (500 et 4500) |
| `FREEBSD-LO0-CSUM.md` | défaut du noyau FreeBSD : réponse corrompue après de l'ESP-in-UDP reçu par `lo0` ; brouillon de rapport |
| `unbound-banc.conf` | résolveur DNS de la passerelle (`local-unbound`) : zones `cloison.internal` et `client.test`, joint à travers le tunnel |
| `swanctl.conf` | terminaison sur `ike0` : connexion `nomade`, pools IPv4 `10.99.1.0/24` et IPv6 `fd99:0:0:1::/64` |

Empreintes SHA-256 des certificats (forme DER) :
- autorité : `2b1fae0839d85ef27f94da27d8115eceb27e3a2a0db969ce2f6d5152c986c3ef`
- `ike0` : `77aaa751c625a64710af2b1eb1851f2046765d191db4bdf23b242dcbe9468177`
- `poste-vm` : `daa3c5bf885334aca2b9419a4c474e097d4677546f8fad918c51d8fd587134cf`

**Clés privées** (autorité, `ike0`, `poste-vm`) : hors dépôt, dans le gestionnaire de mots de passe du porteur. Ce sont des clés de banc uniquement, jamais utilisées en production.

Le profil TCP vise le port **14450**, et non 443 ni 4500 :
- QEMU sans privilège ne peut pas ouvrir un port inférieur à 1024 sur le poste ;
- sous Windows, le port 4500 est réservé par WSL en mode réseau miroir, si bien qu'un relais de port (`portproxy`) n'y écoute jamais.

La VM joint donc le poste sur le port 14450. Un relais de port Windows le renvoie vers `127.0.0.1:4500`, que WSL en mode miroir relie à la redirection de QEMU. Le port 443 reste la valeur par défaut du client.

```
VM Windows ──TCP 14450──▶ poste (portproxy) ──▶ 127.0.0.1:4500 (WSL miroir, QEMU) ──▶ ike0 : relais TCP 4500
                                                                                       └─UDP depuis 127.0.0.2──▶ charon 127.0.0.1:4500
```

## Préparation de la passerelle (`ike0`)
1. `vms/ike0/hostfwd.edge` (hors versionnement) :
   - TCP : `tcp:127.0.0.1:4500-:4500`, limité à la boucle locale du poste ;
   - UDP, pour le profil `banc-udp` seulement : `udp::500-:500` et `udp::4500-:4500`. Il faut aussi le réglage temporaire `sysctl net.ipv4.ip_unprivileged_port_start=500` dans WSL, et l'arrêt d'IKEEXT sur le poste (voir [ikev2-forticlient](../ikev2-forticlient/README.md)).
2. `lab start ike0`. strongSwan, `ipsec` et l'alias `192.168.99.1/32` sur `lo0` y sont déjà (banc lab#2).
3. Réglages de `lo0`, persistants :
   ```sh
   doas sysrc ifconfig_lo0="inet 127.0.0.1/8 -rxcsum -txcsum -rxcsum6 -txcsum6"
   doas sysrc ifconfig_lo0_alias1="inet 127.0.0.2/32"
   doas service netif restart lo0
   ```
   - **Alias `127.0.0.2/32`** : adresse d'où le relais parle à charon (`--source`). Si elle était `127.0.0.1` comme charon, les SA ESP entrant et sortant du client porteraient les mêmes adresses. FreeBSD chiffrerait alors les réponses avec le SA entrant, et le poste les rejetterait.
   - **Délestage des sommes de contrôle désactivé sur `lo0`** : sans ce réglage, la réponse à un paquet reçu par le tunnel est corrompue avant chiffrement. La réponse au ping arrive avec un numéro de séquence ICMP à 65535 et une somme invalide, et Windows la rejette (`pktmon` : « ICMP: invalid checksum »). C'est un défaut du noyau FreeBSD 15, déclenché par `txcsum` : voir [FREEBSD-LO0-CSUM.md](FREEBSD-LO0-CSUM.md).
4. Dans `/usr/local/etc/swanctl/` :
   - `x509ca/autorite-banc.crt` ;
   - `x509/ike0.crt` ;
   - `private/ike0.key` ;
   - [swanctl.conf](swanctl.conf) dans `conf.d/nomade.conf`.

   Retirer `conf.d/` du banc FortiClient, puis `swanctl --load-all`.
5. Relais TCP, construit sur `ike0` depuis helpers (`cloison_ikev2_tcpd`), avec la chaîne épinglée par `rust-toolchain.toml` (rustup du paquet `rustup-init`) :
   ```sh
   cargo build --locked --release && cargo test --locked --release
   doas install -m 555 target/release/cloison-ikev2-tcpd /usr/local/sbin/
   doas install -m 555 cloison_ikev2_tcpd.rc /usr/local/etc/rc.d/cloison_ikev2_tcpd
   doas sysrc cloison_ikev2_tcpd_enable=YES && doas service cloison_ikev2_tcpd start
   ```
   Le service [cloison_ikev2_tcpd.rc](cloison_ikev2_tcpd.rc) tourne sous `nobody`, est relancé par `daemon(8)` et journalise dans syslog. Il passe `--source 127.0.0.2` (variable `cloison_ikev2_tcpd_source`). Il faut une version du relais qui accepte `--source` (helpers#8).
6. **Relais de port sur le poste**, pour une VM Hyper-V sur le commutateur « Default Switch ». `172.31.176.1` est ici l'adresse du poste sur ce commutateur (`Get-NetIPAddress -InterfaceAlias 'vEthernet (Default Switch)'`). En administrateur, sur le poste :
   ```powershell
   netsh interface portproxy add v4tov4 listenaddress=172.31.176.1 listenport=14450 connectaddress=127.0.0.1 connectport=4500
   New-NetFirewallRule -Name CloisonBancPortproxy14450 -DisplayName 'CloisonOS banc client Windows (relais TCP 14450)' `
       -Direction Inbound -Protocol TCP -LocalAddress 172.31.176.1 -LocalPort 14450 -Action Allow -Profile Any
   ```
   Le service « Assistance IP » (`iphlpsvc`) doit tourner ; le redémarrer si le relais n'écoute pas (`netstat -ano | findstr 14450`). À retirer après le banc :
   ```powershell
   netsh interface portproxy delete v4tov4 listenaddress=172.31.176.1 listenport=14450
   Remove-NetFirewallRule -Name CloisonBancPortproxy14450
   ```

État au 2026-12-23 :
- étapes 1 à 6 faites. Le banc FortiClient y est archivé sous `/root/banc-forticlient-2026-12-21/`.
- Relais construit sur `ike0` depuis la branche de helpers#8, avec rustc 1.100.1. Ses tests passent sous FreeBSD. Le binaire est PIE avec BIND_NOW.
- Après un redémarrage d'`ike0` reviennent seuls : l'alias `127.0.0.2`, le délestage désactivé sur `lo0`, le relais avec `--source 127.0.0.2`, et charon.

## DNS dans le tunnel (client-windows#12)
- **Passerelle** : `local-unbound`, du système de base de FreeBSD, avec [unbound-banc.conf](unbound-banc.conf) installé dans `/var/unbound/unbound.conf`, puis `sysrc local_unbound_enable=YES`.
  - Il écoute sur `192.168.99.1`, l'adresse DNS annoncée aux clients.
  - Il ne répond qu'aux adresses virtuelles (`10.99.1.0/24`) et à la passerelle.
  - Il sert la zone par défaut **`cloison.internal`** : `icmp.cloison.internal` désigne la sonde `203.0.113.254`.
  - Il sert aussi la zone simulée d'un client, **`client.test`** (RFC 2606).
- **Sonde de l'ADR-0006** : alias `203.0.113.254/32` sur `lo0` (`sysrc ifconfig_lo0_alias2="inet 203.0.113.254/32"`). Elle est ajoutée à `local_ts` dans [swanctl.conf](swanctl.conf) et à `remote_ts` dans les profils du banc.
- **Attributs envoyés** : DNS `192.168.99.1`, domaines `cloison.internal` et `client.test` (attribut 25, `INTERNAL_DNS_DOMAIN`).
- **Essai du 2026-12-23**, depuis la VM et à travers le tunnel, avec `Resolve-DnsName … -Server 192.168.99.1` :
  - `icmp.cloison.internal` → `203.0.113.254` ;
  - `intranet.client.test` → `192.168.99.1` ;
  - ping de la sonde : 2 à 5 ms.

  Sans serveur explicite, le DNS du poste ne résout pas encore ces noms : la partie client reste à faire (client-windows#12).

## Préparation de la VM Windows
VM utilisée : Windows 11 Pro sous Hyper-V (génération 2, démarrage sécurisé, TPM), sur le commutateur « Default Switch ». Compte administrateur local `essai`, dont le mot de passe est dans le gestionnaire de mots de passe du porteur. Les commandes passent par PowerShell Direct depuis le poste (`Invoke-Command -VMName`).

1. Fichier `hosts` (`C:\Windows\System32\drivers\etc\hosts`) : `172.31.176.1  ike0.banc.cloisonos`, l'adresse du poste sur le Default Switch.
2. Télécharger la version, la vérifier (extrait PowerShell du README de client-windows), puis installer le `.msi`.
3. Copier `profils/banc-tcp` (et `banc-udp`), `pki/poste-vm.crt`, ainsi que la clé `poste-vm.key` tirée du gestionnaire de mots de passe. Puis lancer l'import en administrateur, avec `-ExecutionPolicy RemoteSigned`, sans quoi la politique `Restricted` de Windows 11 bloque le script :
   ```powershell
   powershell.exe -NoProfile -ExecutionPolicy RemoteSigned -File 'C:\Program Files\CloisonOS\tools\Import-CloisonProfile.ps1' -Source .\banc-tcp `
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

## Résultats (2026-12-23)
Pré-version `v0.0.1-rc.1` dans la VM, avec le correctif `0003-windows-virtual-ip` de client-windows#11 et le relais de helpers#8 :
- signature de la version vérifiée dans la VM, installation du `.msi` et import du profil réussis (code 0) ;
- IKE sur TCP établi : AES_GCM_16_256, PRF_HMAC_SHA2_512, ECP_384, authentification mutuelle ECDSA-SHA384 ;
- adresses virtuelles `10.99.1.10` et `fd99:0:0:1::10` posées sur l'interface Wintun `ipsec0`, puis retirées à la déconnexion ;
- CHILD_SA établi et route `192.168.99.0/24` sur `ipsec0` ;
- `ping 192.168.99.1` : 3 réponses sur 3, 2 à 3 ms ;
- TCP vers `192.168.99.1:22` dans le tunnel : bannière SSH d'`ike0` reçue ;
- deux sessions successives : aucune socket ni fil de session ne reste sur `ike0`.

Reste ouvert :
- les attributs DNS (`INTERNAL_IP4_DNS`, domaine) ne sont pas appliqués sous Windows : « handling … attribute failed » dans le journal de charon ;
- l'essai de l'interface par le porteur, en session non élevée.
