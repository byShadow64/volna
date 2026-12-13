// Command fetch-engine prepares a verified engine directory for local use.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/byShadow64/volna/internal/bundle"
)

func parse(args []string, out io.Writer) (dir, archive string, err error) {
	flags := flag.NewFlagSet("fetch-engine", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.Usage = func() {
		fmt.Fprintln(out, "fetch-engine [-archive zapret2.zip] <папка движка>")
		flags.PrintDefaults()
	}
	// An explicit offline request must never silently become a download
	// when, for example, a shell variable expands to an empty path.
	flags.Func("archive", "официальный ZIP zapret2 "+bundle.Version+" для установки без сети", func(value string) error {
		if strings.TrimSpace(value) == "" || archive != "" {
			return errors.New("укажите один путь к архиву")
		}
		archive = value
		return nil
	})
	if err = flags.Parse(args); err != nil {
		return "", "", err
	}
	if flags.NArg() != 1 || strings.TrimSpace(flags.Arg(0)) == "" {
		flags.Usage()
		return "", "", errors.New("не указана папка движка")
	}
	return flags.Arg(0), archive, nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, diag io.Writer) int {
	dir, archive, err := parse(args, diag)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if archive != "" {
		err = bundle.Import(archive, dir)
	} else {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		err = bundle.Fetch(ctx, dir, func(s string) { fmt.Fprintln(diag, s) })
	}
	if err != nil {
		fmt.Fprintln(diag, err)
		return 1
	}
	fmt.Fprintf(out, "zapret2 %s (Windows x64) проверен: %s\n", bundle.Version, dir)
	return 0
}
