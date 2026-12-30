# The `ir` module

The `ir` module sends infrared (IR) codes to the devices of a room, for example the Sky puck and the projector screen.
It also learns the codes of a remote control.
It works on Linux, with a LIRC device such as the MCE USB IR transceiver (`/dev/lirc0`).
On other systems, each emitter is `absent`.

## The model

- The room has one IR queue. Every IR send goes into it.
- An **emitter** is one LIRC device that sends. The emitters are the consumers of the queue.
- An emitter sends one code at a time. The MCE unit is one emitter: it has one transmit engine and two ports. A mask chooses the ports.
- Two MCE units are two emitters. They can send at the same time.
- A **device** is a target of the codes, for example `sky`. The config tells which emitters and ports reach it.
- When two emitters reach a device, the queue uses the first emitter that is free.
- No device owns an emitter.
- Each device has its own device lane. Two commands to one device never overlap, by IR or by another module.
- A send takes the device lane first. Then it waits in the IR queue.

## The `ir` section

```json
"ir": {
  "emitters": {
    "mce": {"device": "/dev/lirc0", "ports": [1, 2]}
  },
  "devices": {
    "sky": {
      "emitters": {"mce": [1]},
      "protocol": "rc6-6-28",
      "frames": 3,
      "codes": {
        "power": {"code": "0x0081A0C", "frames": 5},
        "home": "0x0081ACC"
      }
    },
    "screen": {
      "emitters": {"mce": [2]},
      "protocol": "nec",
      "codes": {"down": "0x04F1"}
    }
  }
}
```

`emitters` gives the emitters by name. Each emitter has these fields:

- `device`: the path of the LIRC device. This field is necessary.
- `ports`: the ports that have an emitter lead, from 1. Without it, the device chooses. The MCE unit then sends on all its ports.

`devices` gives the target devices by name. The name is also the name of the device lane. Each device has these fields. All are optional.

- `emitters`: the emitters that reach the device, each with a list of ports. `[]` is all the ports of the emitter. Without it, every emitter reaches the device.
- `protocol`: the protocol of the codes that give only a value.
- `carrier`: the carrier in Hz. The default is the usual carrier of the protocol.
- `duty`: the duty cycle of the carrier, in percent. The default is 50. tally sets it only when the emitter can.
- `frames`: the number of frames of one press. The default is the usual number of the protocol: 3 for SIRC, else 1.
- `codes`: the codes by name.

A code is a value in the protocol of the device, such as `"0x0081ACC"`.
A code can also be an object with these fields:

- `code`: the value. This field is necessary.
- `protocol`, `carrier` and `frames`: these replace the values of the device for this code.

A hard key of a remote can name a code of this library as its `signal`: see [`harmony-remote.md`](../harmony-remote.md). Then the remote sends it itself.

### Protocols

| Protocol | Value |
|---|---|
| `rc6-0-16` | RC6 mode 0, 16 bits: the address and the command |
| `rc6-6-20`, `rc6-6-24`, `rc6-6-28`, `rc6-6-32` | RC6 mode 6, with this number of bits |
| `nec` | NEC: the address (8 bits) and the command |
| `necx` | Extended NEC: the address (16 bits) and the command |
| `nec32` | NEC with 32 free bits |
| `sirc-12`, `sirc-15`, `sirc-20` | Sony SIRC: the device, the subdevice and the function, as `device << 16 \| subdevice << 8 \| function` |
| `raw` | Marks and spaces in µs, from a mark to a mark: `"+2664 -888 +444 ..."` |
| `pronto` | Pronto hex, learned format `0000`: `"0000 006D 0022 0002 ..."` |

The values are the scancodes of the Linux kernel and `ir-ctl`. Write a value in hex, with `0x`, or in decimal.
RC6 frames are 100 ms apart. NEC sends the full frame once, then repeat frames, as a held key does.
The gap after the last frame is a quiet time. The next send on the emitter waits for it, so two presses do not merge into one.
Each send sets the carrier, the ports and the duty cycle again, because the device keeps the last values.

## Actions

- `ir.send <device> <code> [frames]`: send a code of the library. `frames` replaces the number of frames.
- `ir.raw <device> <protocol> <value> [frames]`: send a code that is not in the library, on the emitters of the device.

```json
{"press": {"action": "ir.send", "args": ["sky", "power"]}}
{"press": {"action": "ir.raw", "args": ["sky", "rc6-6-28", "0x0081A0C", "5"]}}
```

A send fails at once when no emitter of the device is present.
A send waits while the emitters of the device are busy. It has no timeout.

## The `ir` source

The `ir` source gives the state of one emitter. Its argument is the name of the emitter. With one emitter, you can leave out the argument.

| State | Meaning |
|---|---|
| `ready` | The device is open. It can send. |
| `busy` | The emitter sends a code now. |
| `absent` | The device is not there. tally opens it again with backoff: 1 s, then up to 30 s. |

The field `device` is the path of the device.

```json
{"status": {"source": "ir", "args": ["mce"]}, "states": {"absent": {"label": "NO IR"}}}
```

## Learn a remote

```sh
tally ir learn                      # listen on /dev/lirc0
tally ir learn --device /dev/lirc1
```

The command needs no config.
It prints one line for each press of a key: the protocol, the value and the number of frames.
It runs until you push Ctrl+C.

```
rc6-6-28 0x0081A0C x3
sirc-12 0x010014 x3
raw +3400 -1700 +420 -1300 ... x1
```

Put the value of a line in the `codes` of a device. A `raw` line is a frame that no protocol fits. Put it in a code with `"protocol": "raw"`.

On the Pi, the user must be in the `video` group to open `/dev/lirc0`.

## The parts

- `driver/ir`: the encoders and the decoders of the protocols, raw pulses and Pronto hex. It does no I/O.
- `driver/lirc`: the LIRC API of Linux, with `syscall` ioctls.
- `internal/modules/ir`: the module. `internal/modules/ir/lirctest` is a fake LIRC device for tests.
