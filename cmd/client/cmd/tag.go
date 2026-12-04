package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"

	"github.com/spf13/cobra"
)

// tagFields are the tags norn-client tag can change, by flag name.
var tagFields = []string{"label", "device", "purpose", "console"}

// tagCmd changes the tags of a channel
var tagCmd = &cobra.Command{
	Use:   "tag <channel>",
	Short: "Change the tags of a channel",
	Long: `Change the label, device, purpose or console of a channel. A flag with an empty value
removes that tag, --clear removes all four. Other tags (supply, protected) can only be changed
in the configuration file of the server.

The server must run with --allow-tag-write.`,
	Example: `  norn-client tag 2 --label O3C-71 --device "O3C .71" --console ser2net:2000
  norn-client tag 2 --console ""
  norn-client tag 2 --clear`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		index, err := strconv.ParseUint(args[0], 10, 32)
		if err != nil {
			return fmt.Errorf("invalid channel %q", args[0])
		}
		fields, err := tagFieldsFromFlags(cmd)
		if err != nil {
			return err
		}
		remote, err := newRemoteFromFlags()
		if err != nil {
			return err
		}
		return tag(remote, uint(index), fields)
	},
}

// tagFieldsFromFlags returns the fields to change: the flags that were given,
// or all of them, removed, for --clear.
func tagFieldsFromFlags(cmd *cobra.Command) (map[string]*string, error) {
	clearAll, err := cmd.Flags().GetBool("clear")
	if err != nil {
		return nil, err
	}
	fields := map[string]*string{}
	for _, name := range tagFields {
		if !cmd.Flags().Changed(name) {
			continue
		}
		if clearAll {
			return nil, errors.New("--clear removes all tags; it cannot be combined with --" + name)
		}
		value, err := cmd.Flags().GetString(name)
		if err != nil {
			return nil, err
		}
		fields[name] = &value
	}
	if clearAll {
		for _, name := range tagFields {
			fields[name] = nil // null in JSON: remove
		}
	}
	if len(fields) == 0 {
		return nil, errors.New("nothing to change: give --label, --device, --purpose, --console or --clear")
	}
	return fields, nil
}

// tag reads the ETag of the channel and changes its tags with it.
func tag(remote *Remote, index uint, fields map[string]*string) error {
	_, etag, err := remote.Channel(index)
	if err != nil {
		return err
	}
	by := author()
	fields["updated_by"] = &by
	return remote.Tag(index, etag, fields)
}

// author names who changes the tags, as user@host. The server stores it
// as updated_by; it is not checked.
func author() string {
	name := "unknown"
	if current, err := user.Current(); err == nil {
		name = current.Username
	}
	host, err := os.Hostname()
	if err != nil {
		return name
	}
	return name + "@" + host
}

// addTagFlags defines the flags of norn-client tag.
func addTagFlags(cmd *cobra.Command) {
	cmd.Flags().String("label", "", "short name of the channel, unique on the device")
	cmd.Flags().String("device", "", "what is attached to the channel")
	cmd.Flags().String("purpose", "", "power, reset or boot-mode")
	cmd.Flags().String("console", "", "where the serial console of the device is, e.g. ser2net:2000")
	cmd.Flags().Bool("clear", false, "remove label, device, purpose and console")
}

func init() {
	addTagFlags(tagCmd)
	rootCmd.AddCommand(tagCmd)
}
