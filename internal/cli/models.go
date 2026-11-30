package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/evida360/tack/models"
)

const (
	openRouterModelsURL  = "https://openrouter.ai/api/v1/models"
	openRouterHost       = "openrouter.ai"
	remoteModelsTimeout  = 15 * time.Second
	remoteModelsMaxBytes = 8 << 20
)

// modelsCommand is the `tack models` handler.
func modelsCommand(args []string, _ io.Reader, stdout, stderr io.Writer, _ func(string) string) int {
	return runModels(args, stdout, stderr, http.DefaultClient)
}

// runModels runs `tack models [--provider openrouter --remote]` and returns the exit code: 0 ok,
// 1 the remote list could not be fetched, 2 a usage problem. client fetches the remote list.
func runModels(args []string, stdout, stderr io.Writer, client *http.Client) int {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	provider := fs.String("provider", "", "provider whose models to list remotely (openrouter)")
	remote := fs.Bool("remote", false, "list the models the provider offers")
	if code, done := parseFlags(fs, args, stdout, stderr); done {
		return code
	}
	switch {
	case fs.NArg() > 0:
		return configExit(stderr, &configError{Detail: "unexpected argument " + strconv.Quote(fs.Arg(0))})
	case *remote != (*provider != ""):
		return configExit(stderr, &configError{Detail: "--provider and --remote go together"})
	case *remote && *provider != "openrouter":
		return configExit(stderr, &configError{Detail: "--provider must be openrouter, got " + strconv.Quote(*provider)})
	}
	if *remote {
		return listRemote(stdout, stderr, client)
	}

	reg, err := models.Default()
	if err != nil {
		return configExit(stderr, err)
	}
	tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, strings.Join(strings.Fields(catalogue()["CP-SCR06-1"].EN), "\t")) // the CP-SCR06-1 columns
	for _, p := range reg.Profiles() {
		c := p.Caps
		price := "-"
		if p.Pricing != nil {
			price = priceText(p.Pricing.InputPerMTok) + "/" + priceText(p.Pricing.OutputPerMTok)
		}
		_, _ = fmt.Fprintln(tw, strings.Join([]string{
			p.ID, p.Wire, p.Match, strconv.Itoa(c.ContextWindow), strconv.Itoa(c.MaxOutputTokens),
			yesNo(c.Tools), yesNo(c.ParallelTools), string(c.Reasoning), string(c.Cache), string(c.EffortStyle), price,
		}, "\t"))
	}
	_ = tw.Flush()
	say(stdout, "CP-SCR06-3", nil)
	return 0
}

// listRemote prints the model ids of OpenRouter's GET /models, one per line. The response shape
// ({"data":[{"id":...}]}) is assumed until V-14 is checked against the live API.
func listRemote(stdout, stderr io.Writer, client *http.Client) int {
	ids, err := fetchModelIDs(client)
	if err != nil {
		say(stderr, "CP-SCR02-5", map[string]string{"host": openRouterHost, "reason": err.Error()}) // EC-NET-01
		return 1
	}
	for _, id := range ids {
		_, _ = fmt.Fprintln(stdout, id)
	}
	return 0
}

func fetchModelIDs(client *http.Client) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), remoteModelsTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, openRouterModelsURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("HTTP " + strconv.Itoa(resp.StatusCode))
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, remoteModelsMaxBytes)).Decode(&body); err != nil {
		return nil, errors.New("unreadable model list")
	}
	ids := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		if id := stripControl(m.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// stripControl drops every control rune (ESC, tab, newline included) and the bidi embedding, override
// and isolate runes (U+202A-U+202E, U+2066-U+2069), so a listing can neither drive the terminal nor
// reorder what it shows. ZWNJ, ZWJ, LRM and RLM stay.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') {
			return -1
		}
		return r
	}, s)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func priceText(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
