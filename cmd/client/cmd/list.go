package cmd

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

// listCmd lists the channels of the device with their tags and state
var listCmd = &cobra.Command{
	Use:          "list",
	Short:        "List the channels with their state and tags",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		remote, err := newRemoteFromFlags()
		if err != nil {
			return err
		}
		channels, err := remote.Channels()
		if err != nil {
			return err
		}
		return printChannels(cmd.OutOrStdout(), channels)
	},
}

// printChannels writes the channels as a table.
func printChannels(out io.Writer, channels []Channel) error {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	// tabwriter buffers; a write error shows up in Flush
	_, _ = fmt.Fprintln(table, "CHANNEL\tSTATE\tLABEL\tDEVICE\tPURPOSE\tSUPPLY\tCONSOLE")
	for _, c := range channels {
		state := "off"
		if c.On {
			state = "on"
		}
		if c.Protected {
			state += " (protected)"
		}
		_, _ = fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			c.Index, state, c.Label, c.Device, c.Purpose, c.Supply, c.Console)
	}
	return table.Flush()
}

func init() {
	rootCmd.AddCommand(listCmd)
}
