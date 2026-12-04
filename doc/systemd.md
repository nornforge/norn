# Systemd Service


# Installation of the Systemd service file

Please copy the file provided in [scripts/systemd/norn.service](/scripts/systemd/norn.service) to `/etc/systemd/system/norn.service` by using the `sudo` command.

```sh
sudo cp scripts/systemd/norn.service /etc/systemd/system/norn.service
```


## Serial port definition

As mentioned in the [serial port documentation](/doc/serialport.md) it is recommended to use the serial by path approach to clearly identify the correct serial port. To allow the systemd service file to be independent of the serial configuration the recommended way is to use environment variables.


```sh
sudo systemctl edit norn
```

If you prefer like myself the usage of vim for such kind of work you can use

```sh
sudo EDITOR=vim systemctl edit norn
```


This uses the system editor to manipulate the file. Use the serial port you have figured out based on the information from the [serial port documentation](/doc/serialport.md).

```sh
ls /dev/serial/by-path/pci-0000\:00\:14.0-usb-0\:7.1\:1.0 -al
lrwxrwxrwx 1 root root 13 Aug 13 14:37 /dev/serial/by-path/pci-0000:00:14.0-usb-0:7.1:1.0 -> ../../ttyACM0
```

In this example it is `/dev/serial/by-path/pci-0000:00:14.0-usb-0:7.1:1.0`

```ini
[Service]
Environment="NORN_SERIAL_PORT=/dev/serial/by-path/pci-0000:00:14.0-usb-0:7.1:1.0"  
```

## Location and channel tags

To describe the device and its channels (see [Tags in the README](/README.md#tags-location-and-channel-names)),
put the YAML file e.g. at `/etc/norn/norn.yaml` and point the service to it in the same override:

```ini
[Service]
Environment="NORN_CONFIG=/etc/norn/norn.yaml"
```

The service runs as a dynamic user, so the file must be readable for everyone (`chmod 644`).

After changing the file, `sudo systemctl reload norn` applies it without a restart. If the file has a mistake,
the service keeps the tags it had; `journalctl -u norn` shows why.

### Writing tags over the API

With writing enabled, the service replaces the file through a temporary file in the same directory, so both
the file and its directory must be writable by the service. `/etc/norn` is not; use the state directory of the
service, `/var/lib/norn`, which systemd creates and hands to the dynamic user:

```ini
[Service]
Environment="NORN_CONFIG=/var/lib/norn/norn.yaml"
Environment="NORN_ALLOW_TAG_WRITE=true"
```

Copy an existing file there (or create an empty one) before starting the service. Edits by hand are still
possible; run `sudo systemctl reload norn` afterwards, otherwise the server refuses to write over them.

## Troubleshooting

The example systemd service file was tested on Ubuntu, you maybe have to tweak the group for the serial port access from `dialout` to one which fits your distribution.