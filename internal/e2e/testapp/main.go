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
)

func main() {
	approvedPort := flag.Int("port", 8765, "loopback port of the approved origin")
	unapprovedPort := flag.Int("unapproved-port", 8766, "loopback port of the unapproved origin")
	flag.Parse()

	listen := func(port int) (net.Listener, string) {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			log.Fatal(err)
		}
		return l, "http://" + l.Addr().String()
	}
	approved, approvedURL := listen(*approvedPort)
	unapproved, unapprovedURL := listen(*unapprovedPort)
	app, err := e2e.NewExample(unapprovedURL)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf(`approved origin    %s
unapproved origin  %s
username           %s
password           %s
TOTP secret        %s
account ID         %s (/login/account)

To save that account, run this and type the values above:
bin/acred account add demo --site %s

The approved origin lists its pages. Those under /trap leave, or with ?to=reload
reload, when /trap/spring is requested.

To try the extension, load bin/extension unpacked and point your browsers at this
build with: bin/acred extension install
`, approvedURL, unapprovedURL, e2e.FakeUsername, e2e.FakePassword, e2e.FakeSeed, e2e.AccountID, approvedURL)

	failed := make(chan error)
	go func() { failed <- http.Serve(approved, app.Approved()) }()
	go func() { failed <- http.Serve(unapproved, app.Unapproved()) }()
	log.Fatal(<-failed)
}
