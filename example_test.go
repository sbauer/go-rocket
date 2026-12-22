package rocket_test

import (
	"fmt"
	"log"

	rocket "github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/parsers"
)

func ExampleReplay_MatchData() {
	replay, err := parsers.ParseFile("samples/first.replay", parsers.ParseOptions{})
	if err != nil {
		log.Fatal(err)
	}
	match, err := replay.MatchData()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s (%dv%d): Blue %d - Orange %d\n",
		match.MapName, match.TeamSize, match.TeamSize, *match.Team0Score, *match.Team1Score)
	// Output:
	// EuroStadium_P (2v2): Blue 0 - Orange 2
}

func ExampleReplay_Trajectories() {
	replay, err := parsers.ParseFile("samples/first.replay", parsers.ParseOptions{
		DecodeNetwork: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	trajectories, err := replay.Trajectories()
	if err != nil {
		log.Fatal(err)
	}
	var cars, balls int
	for _, tr := range trajectories {
		switch tr.Kind {
		case rocket.TrajectoryKindCar:
			cars++
		case rocket.TrajectoryKindBall:
			balls++
		}
	}
	fmt.Printf("cars=%d balls=%d\n", cars, balls)
	// Output:
	// cars=8 balls=2
}
