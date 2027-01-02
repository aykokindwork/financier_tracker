// Команда dlq показывает и возвращает события, которые не удалось обработать.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/config"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return apperr.ErrDLQUsage
	}

	flags := flag.NewFlagSet("dlq", flag.ContinueOnError)
	topic := flags.String("topic", "", "dead-letter topic")
	force := flags.Bool("force", false, "replay events that reached the replay limit too")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}

	dlq, err := kafkax.NewDLQ(config.KafkaBrokers(), *topic)
	if err != nil {
		return err
	}

	switch args[0] {
	case "list":
		return list(ctx, dlq)
	case "replay":
		res, err := dlq.Replay(ctx, *force)
		fmt.Printf("replayed: %d, skipped: %d\n", res.Sent, res.Skipped) // и при ошибке: часть могла уйти
		return err
	default:
		return apperr.ErrDLQUsage
	}
}

func list(ctx context.Context, dlq *kafkax.DLQ) error {
	letters, err := dlq.List(ctx)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PARTITION\tOFFSET\tFAILED AT\tGROUP\tERROR\tATTEMPTS\tREPLAYS")
	for _, l := range letters {
		fmt.Fprintf(w, "%d\t%d\t%s\t%s\t%s\t%s\t%d\n", l.Partition, l.Offset, l.FailedAt, l.Group, l.Code, l.Attempts, l.Replays)
	}

	if err := w.Flush(); err != nil {
		return err
	}

	fmt.Printf("total: %d\n", len(letters))
	return nil
}
