package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/crathgeb/model-buddy/internal/engine"
)

func writeJSON(w io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func formatPickOutput(w io.Writer, res *engine.PickResult, format string) error {
	switch format {
	case "json":
		return writeJSON(w, res)
	case "flags":
		_, err := fmt.Fprintln(w, joinShellArgs(res.CLIFlags))
		return err
	case "env":
		lines := []string{
			"MODEL_BUDDY_HARNESS=" + posixSingleQuote(res.Harness),
			"MODEL_BUDDY_MODEL=" + posixSingleQuote(res.Model),
			"MODEL_BUDDY_EFFORT=" + posixSingleQuote(res.Effort),
			"MODEL_BUDDY_LANE=" + posixSingleQuote(res.Lane),
			"MODEL_BUDDY_QUOTA_POOL=" + posixSingleQuote(res.QuotaPool),
			"MODEL_BUDDY_RESERVATION_ID=" + posixSingleQuote(res.ReservationID),
			"MODEL_BUDDY_CLI_FLAGS=" + posixSingleQuote(joinShellArgs(res.CLIFlags)),
			"MODEL_BUDDY_COMMAND=" + posixSingleQuote(joinShellArgs(res.Command)),
		}
		_, err := fmt.Fprintln(w, strings.Join(lines, "\n"))
		return err
	case "text":
		var b strings.Builder
		fmt.Fprintf(&b, "Harness: %s\n", res.Harness)
		if res.Effort != "" {
			fmt.Fprintf(&b, "Model:   %s (effort: %s)\n", res.Model, res.Effort)
		} else {
			fmt.Fprintf(&b, "Model:   %s\n", res.Model)
		}
		fmt.Fprintf(&b, "Lane:    %s\n", res.Lane)
		fmt.Fprintf(&b, "Pool:    %s\n", res.QuotaPool)
		fmt.Fprintf(&b, "Command: %s\n", joinShellArgs(res.Command))
		if res.ReservationID != "" {
			fmt.Fprintf(&b, "Reserve: %s\n", res.ReservationID)
		}
		fmt.Fprintf(&b, "Reason:  %s\n", res.Reason)
		if len(res.Warnings) > 0 {
			for _, warn := range res.Warnings {
				fmt.Fprintf(&b, "Warning: %s\n", warn)
			}
		}
		_, err := io.WriteString(w, b.String())
		return err
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
}

// posixSingleQuote wraps s in POSIX single quotes, escaping internal single quotes.
func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellSafeToken returns s unquoted if it consists solely of safe shell characters,
// otherwise returns posixSingleQuote(s).
func shellSafeToken(s string) string {
	if s == "" {
		return "''"
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		safe := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '/' || c == ':' || c == '@' || c == '=' || c == '+'
		if !safe {
			return posixSingleQuote(s)
		}
	}
	return s
}

func joinShellArgs(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = shellSafeToken(a)
	}
	return strings.Join(parts, " ")
}
