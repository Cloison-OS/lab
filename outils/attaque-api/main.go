// SPDX-License-Identifier: BSD-2-Clause

// attaque-api-outil : outil de test de bin/attaque-api (lab#19), pour les cas que curl ne
// sait pas produire : requête HTTP brute sur TLS (Content-Length faux, en-têtes en double),
// envoi lent (slowloris), en-tête PROXY v2 forgé, connexions muettes, rafales concurrentes.
// Bibliothèque standard seulement, aucune dépendance. Compilé sur build0 :
//
//	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go127 build -trimpath -o attaque-api-outil .
//
// Il ne vise que l'adresse donnée par -adresse, qui doit être en 127.0.0.1 (relais du banc,
// redirigé par QEMU) : toute autre adresse est refusée. Le nom vérifié (-nom) et la racine
// (-racine) sont ceux de l'appliance du banc ; aucun certificat n'est accepté sans vérification.
//
// Un jeton de session éventuel arrive par l'entrée standard (-autorisation-stdin), jamais par
// la ligne de commande. Sorties : une ligne « resultat clé=valeur … », lue par le script.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func usage() {
	fmt.Fprint(os.Stderr, `usage : attaque-api-outil <commande> [options]
  brut     requête brute (entrée standard) sur une connexion TLS 1.3 vérifiée
  muettes  connexions ouvertes sans rien envoyer : quand le serveur les ferme-t-il ?
  rafale   requêtes concurrentes (client HTTP), statuts et durées
Options communes : -adresse 127.0.0.1:<port> -nom <nom vérifié> -racine <racine.pem>
`)
	os.Exit(2)
}

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "attaque-api-outil : "+f+"\n", a...)
	os.Exit(1)
}

type commun struct {
	adresse, nom, racine string
}

func (c *commun) drapeaux(fs *flag.FlagSet) {
	fs.StringVar(&c.adresse, "adresse", "", "adresse du relais du banc (127.0.0.1:<port>)")
	fs.StringVar(&c.nom, "nom", "", "nom vérifié dans le certificat de l'API")
	fs.StringVar(&c.racine, "racine", "", "racine de l'appliance (PEM)")
}

// verifier : l'adresse doit être une boucle locale (relais du banc redirigé par QEMU).
func (c *commun) verifier(tlsRequis bool) {
	ap, err := netip.ParseAddrPort(c.adresse)
	if err != nil || !ap.Addr().IsLoopback() || !ap.Addr().Is4() {
		die("adresse %q refusée : 127.0.0.1:<port> seulement (banc)", c.adresse)
	}
	if tlsRequis && (c.nom == "" || c.racine == "") {
		die("-nom et -racine sont obligatoires")
	}
}

func (c *commun) configTLS() *tls.Config {
	pem, err := os.ReadFile(c.racine)
	if err != nil {
		die("racine : %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		die("racine illisible : %s", c.racine)
	}
	return &tls.Config{RootCAs: pool, ServerName: c.nom, MinVersion: tls.VersionTLS13}
}

// enteteProxyV2 : en-tête PROXY v2 (TCP sur IPv4) d'une origine forgée.
func enteteProxyV2(src string) []byte {
	a, err := netip.ParseAddr(src)
	if err != nil || !a.Is4() {
		die("-proxy-v2 : adresse IPv4 attendue")
	}
	b := []byte("\r\n\r\n\x00\r\nQUIT\n")
	b = append(b, 0x21, 0x11, 0, 12)
	s := a.As4()
	b = append(b, s[:]...)
	b = append(b, 10, 0, 3, 15)
	b = binary.BigEndian.AppendUint16(b, 40000)
	b = binary.BigEndian.AppendUint16(b, 443)
	return b
}

// brut : envoie l'entrée standard telle quelle, éventuellement par morceaux espacés (envoi
// lent), et lit la réponse jusqu'à la fermeture par le serveur ou l'attente maximale.
func brut(args []string) {
	fs := flag.NewFlagSet("brut", flag.ExitOnError)
	var c commun
	c.drapeaux(fs)
	morceau := fs.Int("morceau", 0, "taille des morceaux envoyés (0 : tout d'un coup)")
	pause := fs.Duration("pause", time.Second, "pause entre deux morceaux")
	attente := fs.Duration("attente", 20*time.Second, "attente maximale de la réponse")
	proxy := fs.String("proxy-v2", "", "en-tête PROXY v2 forgé, origine donnée, avant TLS")
	sortie := fs.Int("sortie", 4096, "octets de la réponse recopiés après la ligne de résultat")
	_ = fs.Parse(args)
	c.verifier(true)
	charge, err := io.ReadAll(os.Stdin)
	if err != nil {
		die("entrée : %v", err)
	}
	t0 := time.Now()
	brute, err := net.DialTimeout("tcp", c.adresse, 10*time.Second)
	if err != nil {
		fmt.Printf("resultat statut=- fin=connexion duree_ms=0 erreur=%q\n", err.Error())
		return
	}
	defer brute.Close()
	_ = brute.SetDeadline(t0.Add(*attente))
	if *proxy != "" {
		if _, err := brute.Write(enteteProxyV2(*proxy)); err != nil {
			fmt.Printf("resultat statut=- fin=ecriture duree_ms=%d\n", ms(t0))
			return
		}
	}
	conn := tls.Client(brute, c.configTLS())
	if err := conn.Handshake(); err != nil {
		fmt.Printf("resultat statut=- fin=tls duree_ms=%d erreur=%q\n", ms(t0), court(err))
		return
	}
	var (
		recu   []byte
		finLu  = make(chan error, 1)
		envoye int
		finEnv string
	)
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := conn.Read(buf)
			recu = append(recu, buf[:n]...)
			if err != nil {
				finLu <- err
				return
			}
		}
	}()
	pas := *morceau
	if pas <= 0 {
		pas = len(charge)
	}
	var errLu error
	lu := false
envoi:
	for i := 0; i < len(charge); i += pas {
		j := min(i+pas, len(charge))
		n, err := conn.Write(charge[i:j])
		envoye += n
		if err != nil {
			finEnv = "ecriture"
			break
		}
		if j < len(charge) && *morceau > 0 {
			select {
			case errLu = <-finLu:
				lu = true
				finEnv = "fermee-pendant-envoi"
				break envoi
			case <-time.After(*pause):
			}
		}
	}
	if !lu {
		errLu = <-finLu
	}
	fin := "eof"
	var ne net.Error
	switch {
	case errors.Is(errLu, io.EOF):
	case errors.As(errLu, &ne) && ne.Timeout():
		fin = "delai"
	default:
		fin = "erreur"
	}
	if finEnv != "" {
		fin = finEnv + "," + fin
	}
	statut := "-"
	if l, _, ok := strings.Cut(string(recu), "\r\n"); ok && strings.HasPrefix(l, "HTTP/") {
		if f := strings.Fields(l); len(f) >= 2 {
			statut = f[1]
		}
	}
	// Nombre de réponses HTTP reçues sur la connexion (désynchronisation, requêtes en file).
	reponses := strings.Count(string(recu), "HTTP/1.1 ")
	fmt.Printf("resultat statut=%s fin=%s duree_ms=%d envoye=%d recu=%d reponses=%d\n",
		statut, fin, ms(t0), envoye, len(recu), reponses)
	os.Stdout.Write(recu[:min(len(recu), *sortie)])
}

// muettes : n connexions TCP (ou TLS, poignée de main faite) sans aucune requête ; mesure quand
// le serveur les ferme, dans la limite de -duree.
func muettes(args []string) {
	fs := flag.NewFlagSet("muettes", flag.ExitOnError)
	var c commun
	c.drapeaux(fs)
	n := fs.Int("n", 8, "connexions")
	duree := fs.Duration("duree", 20*time.Second, "attente maximale de la fermeture")
	ecart := fs.Duration("ecart", 0, "délai entre deux ouvertures ; chaque durée part alors de la sienne")
	avecTLS := fs.Bool("tls", false, "faire la poignée de main TLS, puis se taire")
	_ = fs.Parse(args)
	c.verifier(*avecTLS)
	var cfg *tls.Config
	if *avecTLS {
		cfg = c.configTLS()
	}
	t0 := time.Now()
	var mu sync.Mutex
	var fermees []int64
	ouvertes, echecs := 0, 0
	var wg sync.WaitGroup
	for i := 0; i < *n; i++ {
		t0 := t0
		if *ecart > 0 {
			time.Sleep(*ecart)
			t0 = time.Now()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			cn, err := net.DialTimeout("tcp", c.adresse, 10*time.Second)
			if err != nil {
				mu.Lock()
				echecs++
				mu.Unlock()
				return
			}
			defer cn.Close()
			_ = cn.SetDeadline(t0.Add(*duree))
			var r io.Reader = cn
			if cfg != nil {
				tc := tls.Client(cn, cfg)
				if err := tc.Handshake(); err != nil {
					mu.Lock()
					echecs++
					fermees = append(fermees, ms(t0))
					mu.Unlock()
					return
				}
				r = tc
			}
			mu.Lock()
			ouvertes++
			mu.Unlock()
			_, err = io.Copy(io.Discard, r)
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return // toujours ouverte à l'échéance
			}
			mu.Lock()
			fermees = append(fermees, ms(t0))
			mu.Unlock()
		}()
	}
	wg.Wait()
	slices.Sort(fermees)
	fmt.Printf("resultat n=%d ouvertes=%d echecs=%d fermees=%d restantes=%d min_ms=%d mediane_ms=%d max_ms=%d\n",
		*n, ouvertes, echecs, len(fermees), *n-len(fermees), quantile(fermees, 0), quantile(fermees, 0.5), quantile(fermees, 1))
}

// rafale : n requêtes par c clients concurrents (connexions réutilisées, ou neuves à chaque
// requête avec -neuves) ; statuts et durées.
func rafale(args []string) {
	fs := flag.NewFlagSet("rafale", flag.ExitOnError)
	var c commun
	c.drapeaux(fs)
	n := fs.Int("n", 100, "requêtes")
	conc := fs.Int("c", 8, "clients concurrents")
	chemin := fs.String("chemin", "/api/v0/status", "chemin demandé")
	methode := fs.String("methode", "GET", "méthode")
	neuves := fs.Bool("neuves", false, "une connexion TLS neuve par requête")
	autoStdin := fs.Bool("autorisation-stdin", false, "en-tête Authorization lu sur l'entrée standard")
	corps := fs.String("corps", "", "corps JSON de chaque requête (jamais un secret)")
	_ = fs.Parse(args)
	c.verifier(true)
	auto := ""
	if *autoStdin {
		l, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && l == "" {
			die("autorisation : %v", err)
		}
		auto = strings.TrimSpace(l)
	}
	tr := &http.Transport{
		TLSClientConfig:   c.configTLS(),
		DisableKeepAlives: *neuves,
		MaxConnsPerHost:   *conc,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", c.adresse)
		},
	}
	cl := &http.Client{Transport: tr, Timeout: 20 * time.Second}
	defer tr.CloseIdleConnections()
	url := "https://" + c.nom + *chemin
	travaux := make(chan struct{})
	var mu sync.Mutex
	statuts := map[string]int{}
	var durees []int64
	t0 := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < *conc; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range travaux {
				t := time.Now()
				k := "erreur"
				var b io.Reader
				if *corps != "" {
					b = strings.NewReader(*corps)
				}
				req, _ := http.NewRequest(*methode, url, b)
				if *corps != "" {
					req.Header.Set("Content-Type", "application/json")
				}
				if auto != "" {
					req.Header.Set("Authorization", auto)
				}
				if rep, err := cl.Do(req); err == nil {
					_, _ = io.Copy(io.Discard, rep.Body)
					rep.Body.Close()
					k = strconv.Itoa(rep.StatusCode)
				}
				mu.Lock()
				statuts[k]++
				durees = append(durees, ms(t))
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < *n; i++ {
		travaux <- struct{}{}
	}
	close(travaux)
	wg.Wait()
	slices.Sort(durees)
	var cles []string
	for k := range statuts {
		cles = append(cles, k)
	}
	slices.Sort(cles)
	var s []string
	for _, k := range cles {
		s = append(s, k+":"+strconv.Itoa(statuts[k]))
	}
	fmt.Printf("resultat n=%d c=%d statuts=%s duree_ms=%d p50_ms=%d p99_ms=%d max_ms=%d\n",
		*n, *conc, strings.Join(s, ","), ms(t0), quantile(durees, 0.5), quantile(durees, 0.99), quantile(durees, 1))
}

func ms(t time.Time) int64 { return time.Since(t).Milliseconds() }

func quantile(v []int64, q float64) int64 {
	if len(v) == 0 {
		return 0
	}
	return v[int(q*float64(len(v)-1))]
}

func court(err error) string {
	s := err.Error()
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "brut":
		brut(os.Args[2:])
	case "muettes":
		muettes(os.Args[2:])
	case "rafale":
		rafale(os.Args[2:])
	default:
		usage()
	}
}
