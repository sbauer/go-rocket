package parsers_test

import (
	"fmt"
	"io/ioutil"
	"log"

	"github.com/sbauer/go-rocket/parsers"
)

func ExampleParseFile() {
	replay, err := parsers.ParseFile("../samples/first.replay", parsers.ParseOptions{
		CRCValidation: parsers.CRCValidationAlways,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s frames=%d\n", replay.HeaderInfo.ClassName, len(replay.Keyframes))
	// Output:
	// TAGame.Replay_Soccar_TA frames=6
}

func ExampleParseBytes() {
	data, err := ioutil.ReadFile("../samples/first.replay")
	if err != nil {
		log.Fatal(err)
	}
	replay, err := parsers.ParseBytes(data, parsers.ParseOptions{
		DecodeNetwork: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("decoded=%d\n", len(replay.Frames))
	// Output:
	// decoded=1477
}
