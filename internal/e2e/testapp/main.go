// Command testapp serves the end-to-end test application on two loopback
// ports and prints the fake account that signs in to it:
//
//	go run ./internal/e2e/testapp
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"

	"github.com/brettinternet/acred/internal/e2e"
	"github.com/brettinternet/acred/internal/totp"
)

const (
	username = "ann@example.com"
	password = "correct horse"    // gitleaks:allow (fake test account)
	seed     = "JBSWY3DPEHPK3PXP" // gitleaks:allow (fake test account)
)

func main() {
	approvedPort := flag.Int("port", 8765, "loopback port of the approved origin")
	unapprovedPort := flag.Int("unapproved-port", 8766, "loopback port of the unapproved origin")
	flag.Parse()

	config, err := totp.Parse(seed)
	if err != nil {
		log.Fatal(err)
	}
	listen := func(port int) (net.Listener, string) {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			log.Fatal(err)
		}
		return l, "http://" + l.Addr().String()
	}
	approved, approvedURL := listen(*approvedPort)
	unapproved, unapprovedURL := listen(*unapprovedPort)
	app := &e2e.App{Username: username, Password: password, TOTP: config, UnapprovedURL: unapprovedURL}

	fmt.Printf(`approved origin    %s
unapproved origin  %s
username           %s
password           %s
TOTP secret        %s
account ID         %s (/login/account)

The approved origin lists its pages. Those under /trap leave, or with ?to=reload
reload, when /trap/spring is requested.

To try the extension, load bin/extension unpacked and point your browsers at this
build with: bin/acred extension install
`, approvedURL, unapprovedURL, username, password, seed, e2e.AccountID)

	failed := make(chan error)
	go func() { failed <- http.Serve(approved, app.Approved()) }()
	go func() { failed <- http.Serve(unapproved, app.Unapproved()) }()
	log.Fatal(<-failed)
}
