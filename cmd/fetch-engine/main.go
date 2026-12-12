// Command fetch-engine prepares a verified engine directory for local use.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/byShadow64/volna/internal/bundle"
)

func main() {
	archive := flag.String("archive", "", "официальный ZIP zapret2 "+bundle.Version+" для установки без сети")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "fetch-engine [-archive zapret2.zip] <папка движка>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 || flag.Arg(0) == "" {
		flag.Usage()
		os.Exit(2)
	}

	dir := flag.Arg(0)
	var err error
	if *archive != "" {
		err = bundle.Import(*archive, dir)
	} else {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		err = bundle.Fetch(ctx, dir, func(s string) { fmt.Fprintln(os.Stderr, s) })
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("zapret2 %s (Windows x64) проверен: %s\n", bundle.Version, dir)
}
