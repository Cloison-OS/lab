# Banc d'interopérabilité : Libreswan face à la passerelle CloisonOS (helpers#5)

Objectif : vérifier qu'un client IKEv2 tiers, **Libreswan sous Linux**, joint la passerelle CloisonOS `ike0` en **IKEv2 et ESP sur TCP** (RFC 9329). La passerelle est strongSwan avec le relais `cloison-ikev2-tcpd` en mode serveur. Côté Linux, l'ESP sur TCP est fait par le noyau (`espintcp`), et non par un relais.

## VM `Interop-Linux` (Hyper-V)
Les VM de banc sont créées sous Hyper-V ; WSL et QEMU ne servent qu'à CloisonOS (`ike0`).

- **Système** : Fedora 45 Cloud, image `Fedora-Cloud-Base-Generic-45-1.4.x86_64.qcow2`. Le fichier CHECKSUM est vérifié par sa signature GPG (clé Fedora 45, `4F50 A611 4CD5 C697 6A7F 1179 655A 4B02 F577 861E`), puis l'image par son empreinte.
- **Noyau** : 7.2.11, avec `CONFIG_INET_ESPINTCP=y`. Debian 13 ne convient pas : ni son noyau standard ni son noyau cloud n'ont `espintcp`, et Libreswan ne peut alors pas faire d'ESP sur TCP.
- **Libreswan** : 5.4.2.
- **Création**, depuis WSL puis PowerShell, sans élévation (compte membre de « Administrateurs Hyper-V ») :
  - `qemu-img convert -O vhdx -o subformat=dynamic`, puis `Resize-VHD` à 12 Go ;
  - génération 2, démarrage sécurisé avec le modèle `MicrosoftUEFICertificateAuthority`, 2 processeurs, 2 Go de mémoire, commutateur « Default Switch » ;
  - configuration au premier démarrage par cloud-init : ISO `cidata` construite avec `xorriso -volid cidata` à partir de [user-data](user-data) et [meta-data](meta-data).
- **Accès** : compte `essai`, par clé SSH seulement. La clé est dans le gestionnaire de mots de passe du porteur. WSL en mode réseau miroir ne joint pas le Default Switch : la VM est donc administrée par `ssh.exe` de Windows.

## Configuration du client
1. **Certificat `interop-linux.banc.cloisonos`**, signé par l'autorité de banc de [client-windows](../client-windows/pki/) : ECDSA P-384, SHA-384, EKU clientAuth. Il est versionné dans [pki/interop-linux.crt](pki/interop-linux.crt), d'empreinte SHA-256 `ed91408e822d3e656c6ec8968156395167b24c0d0c43fe4702927fbc5ef15ffa`. Sa clé privée est dans le gestionnaire de mots de passe du porteur.
2. **Import dans la base NSS de Libreswan** :
   - le couple clé et certificat, par `pk12util -d sql:/var/lib/ipsec/nss` ;
   - l'autorité, par `certutil -A -t "CT,,"`.
3. **Connexion** : [cloison.conf](cloison.conf) dans `/etc/ipsec.d/`. Points notables :
   - `enable-tcp=yes` et `tcp-remoteport=14450`, le port du relais de port Windows du banc ;
   - `right=172.31.176.1`, une adresse et non un nom : Libreswan résout par unbound et ignore `/etc/hosts` ;
   - en Libreswan, le groupe DH de l'ESP s'écrit après un point-virgule : `esp=aes_gcm256;dh20`.
4. **SELinux** : la politique de Fedora n'autorise pluto à se connecter qu'au port TCP 4500. Pour le port du banc :
   ```sh
   sudo semanage port -a -t ipsecnat_port_t -p tcp 14450
   ```

Côté passerelle, rien à changer : la connexion `nomade` de [client-windows](../client-windows/swanctl.conf) accepte tout certificat de l'autorité de banc.

## Résultats (2026-12-23)
- **IKE** :
  - transport `ESPinTCP` vers `172.31.176.1:TCP/14450` ;
  - suite négociée AES_GCM_16_256, PRF_HMAC_SHA2_512, ECP_384 ;
  - signatures ECDSA dans les deux sens : SHA2_512 côté Libreswan, SHA2_384 côté passerelle.
- **Attributs reçus** : adresse virtuelle `10.99.1.11`, DNS `192.168.99.1`, domaine `banc.cloisonos.test`. Libreswan ignore `INTERNAL_IP4_NETMASK` et `INTERNAL_IP4_SUBNET` (« unknown attribute »), sans conséquence.
- **CHILD_SA** : `10.99.1.11/32 === 192.168.99.0/24`, AES_GCM_16_256, DPD actif.
- **Trafic** :
  - `ping 192.168.99.1` : 5 sur 5, 4,7 ms en moyenne ;
  - TCP 22 dans le tunnel : bannière SSH d'`ike0` reçue ;
  - débit, 64 Mo : 50 Mbit/s en réception et 84 Mbit/s en envoi.

Remarques :
- L'autorité de banc a un CN encodé deux fois en UTF-8 : Libreswan affiche « autorit\C3\83\C2\A9 ». C'est sans effet sur la vérification, mais il faudra la corriger au renouvellement de l'autorité.
- Libreswan n'a pas pu écrire `/etc/resolv.conf` (« Permission denied ») : le DNS du tunnel n'est donc pas appliqué sur la VM. C'est sans effet sur ce banc.
- Le service `hypervkvpd` ne remonte pas l'adresse de la VM à Hyper-V. L'adresse se lit dans la table ARP du poste (`Get-NetNeighbor`).
