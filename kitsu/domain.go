package kitsu

import (
	"context"
	"strings"
	"unicode"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes kitsu as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/kitsu-cli/kitsu"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then dereferences
// kitsu:// URIs by routing to the operations Register installs. The same
// Domain also builds the standalone kitsu binary (see cli.NewApp), so the
// binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the kitsu driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "kitsu",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "kitsu",
			Short:  "A command line for kitsu.io anime and manga.",
			Long: `A command line for kitsu.io anime and manga.

kitsu reads public Kitsu data over plain HTTPS, shapes it into
clean records, and prints output that pipes into the rest of your tools. No API
key, nothing to run alongside it.`,
			Site: Host,
			Repo: "https://github.com/tamnd/kitsu-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// anime: single anime by numeric ID.
	kit.Handle(app, kit.OpMeta{Name: "anime", Group: "read", Single: true,
		Summary: "Fetch an anime by numeric ID", URIType: "anime", Resolver: true,
		Args: []kit.Arg{{Name: "id", Help: "anime numeric ID"}}}, getAnime)

	// manga: single manga by numeric ID.
	kit.Handle(app, kit.OpMeta{Name: "manga", Group: "read", Single: true,
		Summary: "Fetch a manga by numeric ID", URIType: "manga", Resolver: true,
		Args: []kit.Arg{{Name: "id", Help: "manga numeric ID"}}}, getManga)

	// top: list top N anime by rating.
	kit.Handle(app, kit.OpMeta{Name: "top", Group: "read", List: true,
		Summary: "List top anime by average rating"}, getTop)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type animeInput struct {
	ID     string  `kit:"arg" help:"anime numeric ID"`
	Client *Client `kit:"inject"`
}

type mangaInput struct {
	ID     string  `kit:"arg" help:"manga numeric ID"`
	Client *Client `kit:"inject"`
}

type topInput struct {
	Limit  int     `kit:"flag,inherit" help:"max results" default:"10"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func getAnime(ctx context.Context, in animeInput, emit func(*Anime) error) error {
	a, err := in.Client.GetAnime(ctx, in.ID)
	if err != nil {
		return mapErr(err)
	}
	return emit(a)
}

func getManga(ctx context.Context, in mangaInput, emit func(*Manga) error) error {
	m, err := in.Client.GetManga(ctx, in.ID)
	if err != nil {
		return mapErr(err)
	}
	return emit(m)
}

func getTop(ctx context.Context, in topInput, emit func(*Anime) error) error {
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	animes, err := in.Client.TopAnime(ctx, limit)
	if err != nil {
		return mapErr(err)
	}
	for _, a := range animes {
		if err := emit(a); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver: the URI-native string functions, pure and network-free ---

// Classify turns any accepted input into the canonical (type, id).
// Numeric string -> "anime"; "m:" prefix + digits -> "manga"; otherwise "anime".
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty kitsu reference")
	}

	// "m:" prefix -> manga
	if strings.HasPrefix(input, "m:") {
		rest := strings.TrimPrefix(input, "m:")
		if isNumeric(rest) {
			return "manga", rest, nil
		}
	}

	// Pure digits -> anime
	if isNumeric(input) {
		return "anime", input, nil
	}

	// Fallback -> anime
	return "anime", input, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "anime":
		return "https://" + Host + "/anime/" + id, nil
	case "manga":
		return "https://" + Host + "/manga/" + id, nil
	default:
		return "", errs.Usage("kitsu has no resource type %q", uriType)
	}
}

// --- helpers ---

// isNumeric reports whether s consists solely of ASCII digits.
func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// mapErr converts a library error into the kit error kind that carries the
// right exit code.
func mapErr(err error) error {
	return err
}
