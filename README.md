# Go Rocket

Go Rocket is an experimental Go library for reading Rocket League replay files.
It parses replay metadata and body tables, with optional gameplay frame decoding.

## Installation

Requires Go 1.24 or newer.

```sh
go get github.com/sbauer/go-rocket
```

## Usage

```go
package main

import (
	"fmt"
	"log"

	"github.com/sbauer/go-rocket/parsers"
)

func main() {
	replay, err := parsers.ParseFile("replay.replay", parsers.ParseOptions{
		CRCValidation: parsers.CRCValidationAlways,
		DecodeNetwork: true,
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("Replay type:", replay.HeaderInfo.ClassName)
	match, err := replay.MatchData()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Map:", match.MapName)
	fmt.Println("Keyframes:", len(replay.Keyframes))
}
```

For an in-memory replay or stream, use `parsers.ParseBytes(data, options)` or
`parsers.ParseReader(reader, options)` (the legacy `source.Source` entrypoints
`parsers.Parse` and `parsers.ParseWithOptions` also remain available).

To decode network frames, use `parsers.ParseWithOptions` with
`parsers.ParseOptions{DecodeNetwork: true}`, or decode an already-parsed
`*rocket.Replay` later with `parsers.DecodeNetwork(replay)` (or
`parsers.DecodeNetworkWithOptions`). This retains `Replay.NetworkData`
and populates `Replay.Frames` (when parsed with `DecodeNetwork: true`); the
default `Parse` skips frame decoding. Pass
`NetworkErrorMode: parsers.NetworkErrorBestEffort` (or
`NetworkDecodeOptions{ErrorMode: parsers.NetworkErrorBestEffort}`) to preserve
parsed header/body data and any complete frames decoded before a network error
alongside a `*parsers.NetworkDecodeError`.
Attribute names can be resolved through `Replay.Objects[update.ObjectIndex]`,
and `update.Value` contains a Go primitive or a typed value from the `rocket`
package.

## Available data

- Header versions and replay properties, including scores, player stats, and goals.
  Scalar and nested `StructProperty` values are in `Property.Value`; array
  elements are in `Property.Groups`. The Go types for each property type are
  documented on `rocket.Property`.
- `Replay.MatchData()` provides typed map, date, match type, score, goal,
  highlight, player-stat, and team data; the original property maps remain
  available for other fields.
- Typed player stats expose unsigned `OnlineID` values and nested
  `EpicAccountID` values when present.
- Levels, keyframes, debug data, tickmarks, packages, objects, and names.
- Class indices and network caches.
- The raw, undecoded network stream in `Replay.NetworkData`.
- When requested, `Replay.Frames` contains actor spawns, deletions, and attribute updates in stream order.
- `Replay.Trajectories()` derives car and ball movement from decoded frames:
  position, rotation, and velocity samples by time and frame, with the player and
  team for each car. It records only known states, in Unreal units. A trajectory
  lasts for one actor's lifetime, so cars start a new one after a kickoff or
  demolition. If the network data was not decoded, it returns
  `rocket.ErrNetworkNotDecoded`.

- `timeline.Build(replay)`, from `github.com/sbauer/go-rocket/timeline`, prepares
  a decoded replay for playback: smooth car and ball movement with cuts where the
  recording skips time, players, and changes of the score, clock, boost and
  stats, plus goals, demolitions, and the boost pads that cars take. The result
  can be encoded as JSON.

Replay text is decoded as UTF-16 or Windows-1252; identifiers use UTF-8.
Strings are returned without their serialized null terminators.

`Replay.OrderedProperties` preserves header order and duplicate names. Array
groups have `OrderedProperties`, and struct values have `OrderedFields`.
Their corresponding `Properties` or `Fields` maps provide the last occurrence
of each name. Both views share property pointers, but adding, removing, or
renaming entries does not automatically synchronize them.

Header and body CRCs are checked by `parsers.Parse` by default. Use
`parsers.ParseWithOptions` with `ParseOptions{CRCValidation: parsers.CRCValidationNever}`
to skip checks, or `CRCValidationOnParseError` to check a section only if parsing it fails.

## Limitations

- Network decoding supports common physics, player ID, loadout, and match
  attributes, but some classes, attributes, and version-specific formats are
  still unsupported. Strict decoding (the default) returns an error and discards
  partial frames; `parsers.NetworkErrorBestEffort` preserves parsed replay data
  and complete frames decoded before the failure alongside the error.
- Some property types and replay version quirks are not supported.

## Tests

Run `go test ./...` to run the test suite offline, which includes the replays in
`samples/`. Sources and coverage for the additional fixtures are documented in
[`samples/boxcars/README.md`](samples/boxcars/README.md). To also decode and
verify frame counts against a local checkout of the full Boxcars replay corpus
(`assets/replays/good/` and `tests/snapshots/`), set `BOXCARS_CORPUS_DIR=/path/to/boxcars`
and run `go test -count=1 ./parsers -run '^TestBoxcarsCorpus$'`. The parser fuzz target can be run with `go test ./parsers -fuzz FuzzParseReplay`.
