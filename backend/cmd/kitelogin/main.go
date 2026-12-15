// kitelogin performs the Kite Connect daily login flow: it prints the
// login URL, then exchanges the request_token you get back for the day's
// access token.
//
// Kite access tokens expire daily (~6 AM IST), so run this each trading
// morning.
//
// Two steps, no terminal prompt needed:
//
//	go run ./cmd/kitelogin                          # prints the login URL
//	go run ./cmd/kitelogin -env ../.env '<token or the whole redirected URL>'
//
// With -env the access token is written into that file as KITE_ACCESS_TOKEN
// and never printed. Run interactively (a real terminal) the helper also
// still prompts for the token.
//
// With -serve the helper listens on the registered redirect address
// (localhost:5173) itself, so after you log in the browser lands on a page
// it is serving, and the token is exchanged and saved with no copying:
//
//	go run ./cmd/kitelogin -env ../.env -serve
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	kiteconnect "github.com/zerodha/gokiteconnect/v4"
)

func main() {
	envFile := flag.String("env", "", "path to a .env file to write KITE_ACCESS_TOKEN into (token is then not printed)")
	serve := flag.Bool("serve", false, "listen on the redirect address and finish the login automatically")
	addrPort := flag.String("port", "5173", "port of the registered redirect URL (with -serve)")
	flag.Parse()

	apiKey := os.Getenv("KITE_API_KEY")
	apiSecret := os.Getenv("KITE_API_SECRET")
	if apiKey == "" || apiSecret == "" {
		fmt.Println("set KITE_API_KEY and KITE_API_SECRET")
		os.Exit(1)
	}
	kc := kiteconnect.New(apiKey)

	if *serve {
		if err := runServe(kc, apiSecret, *envFile, *addrPort); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}

	raw := flag.Arg(0)
	if raw == "" {
		raw = os.Getenv("KITE_REQUEST_TOKEN")
	}
	if raw == "" {
		fmt.Println("1. Open this URL and log in with your Zerodha account:")
		fmt.Println("   " + kc.GetLoginURL())
		fmt.Println("2. After login you are redirected to your registered redirect URL")
		fmt.Println("   with ?request_token=... in the address bar.")
		if !isTerminal(os.Stdin) {
			fmt.Println("3. Run again with that token (or the whole address from the bar):")
			fmt.Println("   go run ./cmd/kitelogin -env ../.env '<request_token>'")
			return
		}
		fmt.Print("3. Paste the request_token here: ")
		raw, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.TrimSpace(raw) == "" {
			// No input (e.g. run from a tool with no keyboard): not an error.
			fmt.Println("\nNo token entered. Run again with it:")
			fmt.Println("   go run ./cmd/kitelogin -env ../.env '<request_token>'")
			return
		}
	}

	requestToken := ExtractRequestToken(raw)
	if requestToken == "" {
		fmt.Println("no request token found in the input")
		os.Exit(1)
	}

	session, err := kc.GenerateSession(requestToken, apiSecret)
	if err != nil {
		fmt.Println("session generation failed:", err)
		fmt.Println("(a request_token works once and expires in minutes: log in again for a new one)")
		os.Exit(1)
	}

	if *envFile == "" {
		fmt.Println("\nSuccess! Put this in your .env:")
		fmt.Println("KITE_ACCESS_TOKEN=" + session.AccessToken)
		return
	}
	if err := SetEnvVar(*envFile, "KITE_ACCESS_TOKEN", session.AccessToken); err != nil {
		fmt.Println("login worked but writing the token failed:", err)
		os.Exit(1)
	}
	fmt.Printf("Success! KITE_ACCESS_TOKEN written to %s (valid until about 6 AM IST tomorrow).\n", *envFile)
}

var tokenRE = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// ExtractRequestToken accepts a bare token or the whole redirected address
// (http://localhost:5173/?request_token=abc&action=login&status=success)
// and returns the token, or "" when none can be found.
func ExtractRequestToken(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "request_token=") {
		s = strings.ReplaceAll(s, "&amp;", "&")
		if u, err := url.Parse(s); err == nil {
			s = u.Query().Get("request_token")
		}
	}
	if tokenRE.MatchString(s) {
		return s
	}
	return ""
}

// SetEnvVar sets name=value in a .env file, replacing an existing line or
// appending one, and keeps the file's permissions.
func SetEnvVar(path, name, value string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	line := name + "=" + value
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `=.*$`)
	var out string
	if re.Match(b) {
		out = re.ReplaceAllLiteralString(string(b), line)
	} else {
		out = strings.TrimRight(string(b), "\n") + "\n" + line + "\n"
	}
	return os.WriteFile(path, []byte(out), info.Mode().Perm())
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// runServe waits for Kite to redirect the browser back to us, exchanges the
// request_token it carries, and saves the access token.
func runServe(kc *kiteconnect.Client, apiSecret, envFile, port string) error {
	if envFile == "" {
		return fmt.Errorf("-serve needs -env so the token can be saved (it is never printed)")
	}
	done := make(chan struct{})
	h := newCallbackHandler(
		func(rt string) (string, error) {
			sess, err := kc.GenerateSession(rt, apiSecret)
			if err != nil {
				return "", err
			}
			return sess.AccessToken, nil
		},
		func(tok string) error { return SetEnvVar(envFile, "KITE_ACCESS_TOKEN", tok) },
		done,
	)
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}

	// "localhost" can mean IPv4 or IPv6 depending on the browser: serve both,
	// and only on this machine.
	served := 0
	for _, host := range []string{"127.0.0.1", "[::1]"} {
		ln, err := net.Listen("tcp", host+":"+port)
		if err != nil {
			continue
		}
		served++
		go srv.Serve(ln)
	}
	if served == 0 {
		return fmt.Errorf("port %s is in use: stop whatever is on it and run again", port)
	}

	fmt.Println("1. Open this URL and log in with your Zerodha account:")
	fmt.Println("   " + kc.GetLoginURL())
	fmt.Printf("2. You will be sent back to http://localhost:%s/ and this finishes by itself.\n", port)
	fmt.Println("   Waiting (up to 10 minutes)...")

	select {
	case <-done:
		fmt.Printf("Success! KITE_ACCESS_TOKEN written to %s (valid until about 6 AM IST tomorrow).\n", envFile)
	case <-time.After(10 * time.Minute):
		srv.Close()
		return fmt.Errorf("timed out waiting for the login")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

// newCallbackHandler serves the redirect target. A request carrying a valid
// request_token is exchanged and saved once; anything else gets a waiting
// page, and a failed exchange keeps the handler waiting for another try.
func newCallbackHandler(exchange func(string) (string, error), save func(string) error, done chan<- struct{}) http.Handler {
	var finished bool
	page := func(w http.ResponseWriter, code int, title, msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(code)
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>%s</title>
<body style="font:16px system-ui;max-width:32rem;margin:15vh auto;padding:0 1rem"><h2>%s</h2><p>%s</p></body>`, title, title, msg)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if finished {
			page(w, http.StatusOK, "Already logged in", "You can close this tab.")
			return
		}
		rt := ExtractRequestToken(r.URL.Query().Get("request_token"))
		if rt == "" {
			page(w, http.StatusOK, "Waiting for Kite login", "Open the login link from the terminal, then you will be sent back here.")
			return
		}
		tok, err := exchange(rt)
		if err != nil {
			page(w, http.StatusBadGateway, "Login did not complete",
				"Kite rejected the token (it works once and expires in minutes). Open the login link again.")
			return
		}
		if err := save(tok); err != nil {
			page(w, http.StatusInternalServerError, "Logged in, but saving failed", "Check the terminal output.")
			return
		}
		finished = true
		page(w, http.StatusOK, "Kite login complete", "The access token is saved. You can close this tab.")
		close(done)
	})
}
