/*
Copyright © 2023 Christian Ege <ch@ege.io>

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package cmd

import (
	"fmt"
	"strconv"

	"github.com/nornforge/norn/server"
	"github.com/spf13/cobra"
	"go.bug.st/serial"
)

func serverCommand(cmd *cobra.Command, args []string) error {
	conf := server.ServerConfig{
		BindAddress: "localhost",
		Port:        8080,
	}

	var err error = nil

	conf.BindAddress, err = cmd.Flags().GetString("bind")
	if err != nil {
		return err
	}

	conf.Port, err = cmd.Flags().GetUint16("port")
	if err != nil {
		return err
	}

	conf.Timeout, err = rootCmd.PersistentFlags().GetDuration("timeout")
	if err != nil {
		return err
	}

	configPath, err := cmd.Flags().GetString("config")
	if err != nil {
		return err
	}
	// Read before opening the device, so a broken file is reported right away
	if configPath != "" {
		conf.Tags, err = server.LoadTags(configPath)
		if err != nil {
			return err
		}
		conf.ConfigPath = configPath
	}

	conf.AllowTagWrite, err = cmd.Flags().GetBool("allow-tag-write")
	if err != nil {
		return err
	}

	serialPortName, err := rootCmd.PersistentFlags().GetString("device")
	if err != nil {
		return err
	}

	fmt.Println("Opening serial device: ", serialPortName)

	mode := &serial.Mode{
		BaudRate: 115200,
		Parity:   serial.NoParity,
		DataBits: 8,
		StopBits: serial.OneStopBit,
	}
	serialPort, err := serial.Open(serialPortName, mode)
	if err != nil {
		fmt.Printf("Error: while opening serial device: %s", serialPortName)
		return err
	}
	conf.SerialDevice = serialPort
	defer serialPort.Close()
	return server.Serve(&conf)
}

// serverCmd represents a REST server to serve the relays
var serverCmd = &cobra.Command{
	Use:          "server",
	Short:        "Serves the Relays over a REST API",
	SilenceUsage: true,
	RunE:         serverCommand,
}

func init() {
	serverCmd.Flags().Uint16("port", 8080, "The port the relays service is listening on")
	serverCmd.Flags().String("config", getEnv("NORN_CONFIG", ""), "A YAML file with the location of the device and tags for its channels; read again on SIGHUP")
	allowTagWrite, _ := strconv.ParseBool(getEnv("NORN_ALLOW_TAG_WRITE", "false"))
	serverCmd.Flags().Bool("allow-tag-write", allowTagWrite, "Allow clients to change the tags over PATCH /api/v2/channels/{index}; they are written to --config")
	serverCmd.Flags().String("bind", "127.0.0.1", "The address the relays service is binding on")
	rootCmd.AddCommand(serverCmd)
}
