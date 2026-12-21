# Banc IKEv2 : strongSwan face à FortiClient 7.4.3 (lab#2)

Objectif : vérifier, **en UDP et avant tout développement TCP**, que FortiClient VPN 7.4.3 (version gratuite, Windows) applique une réponse de mode configuration complète de strongSwan. La réponse attendue contient adresse, masque, DNS, domaine et sous-réseaux du tunnel partagé. On vérifie aussi les méthodes d'authentification que FortiClient accepte (ADR-0019).

## Disposition
- **Serveur** : VM `ike0` du banc, FreeBSD 15.2, strongSwan 6.2.0 (paquet). Carte `edge` : redirection UDP 500 et 4500 du poste (`vms/ike0/hostfwd.edge`). La VM est hors versionnement ; ce répertoire en garde la configuration.
- **Client** : FortiClient 7.4.3 sur **un autre PC Windows du LAN**, avec le certificat utilisateur émis par la DSI. Sur la même machine que le serveur, FortiClient entrerait en conflit avec lui sur les ports UDP 500 et 4500.
- **Authentification** :
  - serveur : certificat de l'autorité de banc (ECDSA P-384) ;
  - client : certificat DSI, dont les autorités sont à placer dans `x509ca/` sur `ike0`.
- **Réseau interne fictif** : `192.168.99.1` (alias de `lo0` sur `ike0`), seul sous-réseau du tunnel partagé.

## Préparation du serveur (`ike0`)
1. `lab create ike0`, puis `vms/ike0/ssh.port` libre. Lignes `udp::500-:500` et `udp::4500-:4500` dans `vms/ike0/hostfwd.edge`, puis `lab start ike0`.
2. `pkg install strongswan` ; `kldload ipsec` (et `kld_list+=ipsec`) ; alias `192.168.99.1/32` sur `lo0`.
3. PKI de banc avec `pki` (ECDSA P-384, SHA-384) : autorité, puis certificat serveur avec l'adresse LAN du poste en SAN. La clé de l'autorité est rangée hors de `swanctl/private`, pour que charon ne la charge pas.
4. [swanctl.conf](swanctl.conf) dans `/usr/local/etc/swanctl/conf.d/` ; `strongswan_enable=YES`, `swanctl --load-all`.
5. Autorités de la DSI (certificats publics seulement) dans `/usr/local/etc/swanctl/x509ca/`, puis `swanctl --load-all`.

## Contraintes du poste
- **QEMU sans privilège** ne peut pas ouvrir UDP 500 et 4500, ports inférieurs à 1024. Il faut un réglage temporaire de WSL, qui disparaît au redémarrage de WSL : `sysctl net.ipv4.ip_unprivileged_port_start=500`.
- **WSL en mode réseau miroir** : l'adresse LAN de WSL est celle de Windows. Le pare-feu Windows (règles Hyper-V du mode miroir) doit laisser entrer UDP 500 et 4500.

## Côté client (Windows, FortiClient 7.4.3)
1. Importer `ca-banc-ikev2.crt` dans les autorités racines de confiance, après avoir vérifié son empreinte SHA-256.
2. Créer une connexion IPsec :
   - passerelle : adresse LAN du poste serveur ;
   - **IKEv2** ;
   - authentification par certificat (certificat DSI de l'utilisateur) ;
   - mode configuration activé.
3. Une fois connecté, relever :
   - `ipconfig /all` : adresse, **masque**, DNS, suffixe DNS de l'interface FortiClient ;
   - `route print -4` : route `192.168.99.0/24` ;
   - `ping 192.168.99.1` ;
   - journal de FortiClient.
4. Côté serveur : `swanctl --list-sas` et le journal de charon. Ils indiquent les attributs reçus et envoyés et les algorithmes négociés.

## Résultats (2026-12-21, FortiClient VPN gratuit 7.4.3, strongSwan 6.2.0)
1. **Mode configuration : levé côté serveur.**
   - FortiClient demande adresse, masque, sous-réseaux, DNS et domaine, avec leurs équivalents IPv6, même quand son profil désactive le mode configuration.
   - strongSwan répond : `CPRP(ADDR DNS MASK SUBNET DOMAIN)`.
   - La limite constatée avec Libreswan (adresse seule, sans masque) ne se pose pas avec strongSwan.
2. **Algorithmes :** IKE AES-256-GCM, PRF SHA-512, ECP-384 ; ESP AES-256-GCM avec PFS ECP-384, encapsulé en UDP 4500. Tout est conforme à l'ADR-0009.
3. **Certificat serveur, contraintes propres à FortiClient :**
   - **ECDSA non validé** : avec un certificat serveur ECDSA P-384, FortiClient échoue sans même lancer sa validation de certificat ;
   - **clé RSA nécessaire** ;
   - **contrôle du sujet** (`cert_subjectcheck`) : il échoue quand la passerelle est désignée par une **adresse IP** dans le profil, que le CN soit l'adresse ou le nom attendu. Les noms alternatifs ne sont pas pris en compte. La passerelle doit sans doute être désignée par un nom égal au CN (non vérifié, essais arrêtés) ;
   - **autorité de confiance** dans le magasin de l'**ordinateur local**, pas celui de l'utilisateur, car le moteur IPsec tourne en service système.
4. **Signature IKEv2 : méthode 1 seulement** (RSA avec SHA-1, RFC 7296), dans les deux sens. FortiClient n'envoie pas `SIGNATURE_HASH_ALGORITHMS` (RFC 7427), constat confirmé pour la version gratuite.

**Essais arrêtés le 2026-12-21** : FortiClient VPN gratuit ne gère pas les signatures et empreintes des RFC récentes (RFC 7427, SHA-2). Il est hors d'usage pour CloisonOS, et les contraintes restantes ne changent pas la décision.

**Décision (porteur, 2026-12-21, ADR-0009) :** RFC 7427 obligatoire, méthode 1 refusée sans exception. **FortiClient VPN gratuit n'est pas pris en charge.** La configuration [swanctl.conf](swanctl.conf) l'applique (`auth = pubkey-sha256-sha384-sha512`). Le banc reste une référence d'interopérabilité pour le mode configuration et, plus tard, pour TCP (RFC 9329).

**Contraintes du poste rencontrées :**
- ports UDP 500 et 4500 occupés par le service IKE de Windows (IKEEXT), à arrêter pendant le banc en mode réseau miroir ;
- réglage `ip_unprivileged_port_start=500` dans WSL.

**Restent à vérifier :**
- la prise en charge de la RFC 7427 par FortiClient sous licence (géré par EMS) ;
- les clients macOS, iOS et Android ;
- la révocation : les listes de l'organisation étaient injoignables depuis le banc. strongSwan a accepté les certificats sans vérifier leur révocation ; en production, révocation stricte, avec des points de distribution joignables.
