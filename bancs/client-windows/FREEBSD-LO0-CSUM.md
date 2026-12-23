# Défaut FreeBSD : réponse corrompue après de l'ESP-in-UDP reçu par `lo0`

Constaté sur le banc du client Windows, le 2026-12-23, sous FreeBSD 15.2-RELEASE (amd64), avec strongSwan 6.2.0 et la pile IPsec du noyau (`kernel-pfkey`).

## Symptôme
La passerelle `ike0` reçoit l'ESP encapsulé dans UDP (RFC 3948) par la boucle locale. C'est le cas dès qu'un relais en espace utilisateur termine IKEv2 et ESP sur TCP (RFC 9329) et remet les datagrammes à charon sur `127.0.0.1:4500`. Le tunnel s'établit et les paquets du client sont bien déchiffrés. Mais la réponse ICMP à un ping arrive au client avec deux défauts :
- son numéro de séquence est remplacé par `0xFFFF` (octets 6 et 7 de l'en-tête ICMP) ;
- sa somme ICMP n'est donc plus valide.

Windows la rejette (`pktmon` : « ICMP: invalid checksum »). Les connexions TCP ouvertes depuis le client fonctionnent, car TCP construit ses réponses dans de nouveaux mbufs.

## Déclencheur
Le délestage de la somme de contrôle **en émission** sur `lo0`, actif par défaut :

| `lo0` | ping dans le tunnel |
|---|---|
| `txcsum rxcsum` (défaut) | échec |
| `txcsum -rxcsum` | échec |
| `-txcsum rxcsum` | réussi |
| `-txcsum -rxcsum` | réussi |

## Mécanisme (sources `releng/15.2`)
1. Le relais envoie le datagramme ESP-in-UDP à charon par une socket UDP. `udp_output()` (`sys/netinet/udp_usrreq.c`, vers la ligne 1468) demande une somme différée : `csum_flags = CSUM_UDP` et `csum_data = offsetof(struct udphdr, uh_sum)`, soit 6.
2. `lo0` annonce `CSUM_IP_UDP` dans `if_hwassist` (`LO_CSUM_FEATURES`, `sys/net/if_loop.c`). `ip_output()` ne calcule donc pas la somme et laisse l'indicateur d'émission sur le mbuf. `looutput()` remet ensuite le paquet en réception sans retirer les indicateurs d'émission : il ne retire que `LO_CSUM_SET`, et seulement quand `rxcsum` est désactivé.
3. À la décapsulation, `udp_ipsec_input()` (`sys/netipsec/udpencap.c`, vers la ligne 217) retire `CSUM_DATA_VALID | CSUM_PSEUDO_HDR`, mais pas `CSUM_UDP`. Le paquet intérieur déchiffré par ESP garde donc `CSUM_UDP` et `csum_data = 6`.
4. `icmp_reflect()` réutilise ce mbuf pour la réponse à l'écho, et `icmp_send()` calcule une somme ICMP correcte.
5. À la sortie IPsec, `ipsec4_process_packet()` (`sys/netipsec/ipsec_output.c`, vers la ligne 238) voit `CSUM_DELAY_DATA` et appelle `in_delayed_cksum()`. Cette fonction traite le paquet ICMP comme de l'UDP :
   - elle lit une « longueur UDP » à l'octet 4 de l'en-tête ICMP, c'est-à-dire l'identifiant de l'écho ;
   - elle calcule une somme sur ce nombre d'octets ;
   - elle l'écrit à l'octet 6, à la place du numéro de séquence. Le banc a observé `0xFFFF`.

   La somme ICMP déjà calculée n'est plus juste.

Est touchée toute réponse que le noyau construit dans le mbuf reçu, comme l'écho ICMP. Les erreurs ICMP ne le sont pas : `icmp_error()` construit un nouveau mbuf.

## Contournement (CloisonOS)
Désactiver le délestage sur `lo0`, dans `/etc/rc.conf` :

```sh
ifconfig_lo0="inet 127.0.0.1/8 -rxcsum -txcsum -rxcsum6 -txcsum6"
```

Seul `-txcsum` est nécessaire pour IPv4. Les quatre réglages sont désactivés par symétrie, car le chemin IPv6 est analogue (`CSUM_UDP_IPV6`, `CSUM_DELAY_DATA_IPV6`). Coût : les sommes UDP et TCP échangées par la boucle locale sont calculées en logiciel.

## Correctifs possibles du noyau
- Dans `udp_ipsec_input()` : retirer aussi les indicateurs d'émission (`CSUM_DELAY_DATA`, et `CSUM_DELAY_DATA_IPV6` pour IPv6) au moment où l'en-tête UDP est retiré.
- Plus généralement, dans `looutput()` ou `if_simloop()` : ne garder aucun indicateur d'émission sur un paquet qui repasse en réception.

---

## Brouillon de rapport pour bugs.freebsd.org (non envoyé)

**Component**: kern, **Version**: 15.2-RELEASE

**Summary**: IPsec: stale CSUM_UDP on ESP-in-UDP received via lo0 corrupts reflected ICMP replies (seq overwritten by 0xffff)

**Description**:

On a host running strongSwan with kernel IPsec (pfkey), UDP-encapsulated ESP (RFC 3948) arrives over lo0. This happens whenever a userland relay terminates IKEv2/ESP over TCP (RFC 9329) and forwards the datagrams to charon on 127.0.0.1:4500. With the default lo0 `txcsum`, the decrypted inner packet keeps the transmit-side delayed checksum request of the outer UDP datagram.

Path, from releng/15.2:

1. `udp_output()` sets `csum_flags = CSUM_UDP` and `csum_data = offsetof(struct udphdr, uh_sum)`.
2. lo0 advertises `CSUM_IP_UDP` in `if_hwassist`, so `ip_output()` leaves the checksum undone. `looutput()`/`if_simloop()` loop the packet back without clearing the TX flags.
3. `udp_ipsec_input()` strips the UDP header and clears only `CSUM_DATA_VALID | CSUM_PSEUDO_HDR`. The flag `CSUM_UDP` survives ESP decryption on the inner packet.
4. `icmp_reflect()` reuses the mbuf for the echo reply.
5. `ipsec4_process_packet()` sees `CSUM_DELAY_DATA` and calls `in_delayed_cksum()`, which treats the ICMP message as UDP. It writes its result at offset 6, the ICMP sequence number; 0xffff was observed. The ICMP checksum is now wrong, and the peer drops the reply.

How to reproduce:
- Run strongSwan 6.2 with `kernel-pfkey` and a roadwarrior connection with a virtual IP.
- Have ESP-in-UDP reach charon through lo0. A TCP encapsulation relay listening on TCP 4500 sends from a distinct loopback address (127.0.0.2) to 127.0.0.1:4500.
- Ping a local address of the gateway from the client: the replies carry seq 0xffff and a bad ICMP checksum.
- `ifconfig lo0 -txcsum` makes the problem disappear. `-rxcsum` alone does not.

Suggested fix: clear `CSUM_DELAY_DATA` (and `CSUM_DELAY_DATA_IPV6`) in `udp_ipsec_input()` together with the RX flags. Alternatively, drop all TX checksum flags in `looutput()` before `if_simloop()`.

Workaround: `ifconfig lo0 -txcsum -txcsum6`.
