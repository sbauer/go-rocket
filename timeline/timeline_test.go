package timeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"testing"

	rocket "github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/parsers"
)

func TestBuildFixtures(t *testing.T) {
	for _, tt := range []struct {
		name         string
		players      []string
		blue, orange int
		goals        []string
		demos, cuts  int
		overtime     bool
		sentPerfect  bool // Times in the recording are already accurate.
	}{
		{
			name:    "first",
			players: []string{"AverageJoeMomma1/0", "Tokyno23/1", "drwfan1926/0", "public.void/1"},
			orange:  2, goals: []string{"public.void", "public.void"}, cuts: 1,
		},
		{
			name: "third",
			players: []string{
				"Cavs/0", "Girthulese/1", "Myrtle/0", "PrettyFlyForASenpai/1", "SPEAKEAZY/1", "Swabbie/0",
				"TheRecRolePlayer/0", "sbauer/0",
			},
			blue: 4, orange: 3,
			goals: []string{"Girthulese", "Girthulese", "SPEAKEAZY", "TheRecRolePlayer", "sbauer", "sbauer", "Cavs"},
			demos: 1, cuts: 6, overtime: true,
		},
		{
			// The player demolishes their own car four times.
			name: "boxcars/3cdd", players: []string{"Drogings/1"},
		},
		{
			// The only goal is one frame past the end of the recording.
			name: "boxcars/07e9", players: []string{"Nadir/1"}, orange: 1, goals: []string{"Nadir"}, sentPerfect: true,
		},
		{
			name: "boxcars/7083",
			players: []string{
				"Beast/0", "Leon/0", "Nutzlich/1", "Pringles/0", "Vestral/1", "Wolfman/0", "zedomarG&K/0",
			},
			blue: 3, orange: 6,
			goals: []string{
				"Pringles", "Pringles", "Nutzlich", "Nutzlich", "Nutzlich", "Nutzlich", "Nutzlich", "zedomarG&K", "Nutzlich",
			},
			demos: 1, cuts: 9,
		},
		{
			name:    "boxcars/d52eb",
			players: []string{"Fryzigg/0", "FunFactJac/1", "Mungo DJ/1", "[ZSU] RyanTheHawaiianSeaLion/0"},
			blue:    4, orange: 3,
			goals: []string{
				"Fryzigg", "Mungo DJ", "Fryzigg", "FunFactJac", "Mungo DJ", "Fryzigg", "[ZSU] RyanTheHawaiianSeaLion",
			},
			cuts: 6, overtime: true,
		},
		{
			name: "boxcars/MaxNumJumps", players: []string{"Jester/0", "rgewfewfd/1"}, orange: 7,
			goals: []string{
				"rgewfewfd", "rgewfewfd", "rgewfewfd", "rgewfewfd", "rgewfewfd", "rgewfewfd", "rgewfewfd",
			},
			demos: 3, cuts: 6, sentPerfect: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			replay, err := parsers.ParseFile("../samples/"+tt.name+".replay", parsers.ParseOptions{DecodeNetwork: true})
			if err != nil {
				t.Fatal(err)
			}
			timeline, err := Build(replay)
			if err != nil {
				t.Fatal(err)
			}
			checkTimeline(t, replay, timeline)

			var players, goals []string
			for _, player := range timeline.Players {
				if player.Team == nil {
					t.Fatalf("player %q has no team", player.Name)
				}
				players = append(players, fmt.Sprintf("%s/%d", player.Name, *player.Team))
			}
			sort.Strings(players)
			if !reflect.DeepEqual(players, tt.players) {
				t.Errorf("got players %q, want %q", players, tt.players)
			}
			for _, goal := range timeline.Goals {
				goals = append(goals, goal.Name)
				if goal.Player == nil || timeline.Players[*goal.Player].Name != goal.Name {
					t.Errorf("goal by %q is not linked to its scorer", goal.Name)
				}
			}
			if !reflect.DeepEqual(goals, tt.goals) {
				t.Errorf("got goals by %q, want %q", goals, tt.goals)
			}
			final := timeline.Score[len(timeline.Score)-1]
			if final.Blue != tt.blue || final.Orange != tt.orange {
				t.Errorf("got final score %d-%d, want %d-%d", final.Blue, final.Orange, tt.blue, tt.orange)
			}
			if len(timeline.Demos) != tt.demos || len(timeline.Cuts) != tt.cuts {
				t.Errorf("got %d demos and %d cuts, want %d and %d", len(timeline.Demos), len(timeline.Cuts), tt.demos, tt.cuts)
			}
			if last := timeline.Clock[len(timeline.Clock)-1]; last.Overtime != tt.overtime {
				t.Errorf("got final clock %+v, want overtime %v", last, tt.overtime)
			}

			for i, phase := range timeline.Phases {
				var numbers []int
				for _, countdown := range timeline.Countdown {
					if countdown.Time >= phase.Time && (i+1 == len(timeline.Phases) || countdown.Time <= timeline.Phases[i+1].Time) {
						numbers = append(numbers, countdown.Number)
					}
				}
				if phase.Name == "Countdown" && !reflect.DeepEqual(numbers, []int{3, 2, 1, 0}) {
					t.Errorf("the countdown at %d shows %v", phase.Time, numbers)
				}
			}

			recorded, corrected := interpolationErrors(replay, timeline)
			if corrected > 1.5 || !tt.sentPerfect && corrected > recorded/5 {
				t.Errorf("median interpolation error is %.2f uu, from %.2f uu at the recorded times", corrected, recorded)
			}
		})
	}
}

// checkTimeline checks what must hold for every timeline.
func checkTimeline(t *testing.T, replay *rocket.Replay, timeline *Timeline) {
	t.Helper()
	trajectories, err := replay.Trajectories()
	if err != nil {
		t.Fatal(err)
	}
	clock := newFrameClock(replay.Frames)
	s := scanFrames(replay)

	next := 0
	for _, trajectory := range trajectories {
		end := s.tracked[trajectoryKey{trajectory.ActorID, trajectory.Instance}].end
		samples := trajectory.Samples
		for len(samples) > 0 && samples[len(samples)-1].Frame > end {
			samples = samples[:len(samples)-1]
		}
		for len(samples) > 0 {
			track := timeline.Tracks[next]
			next++
			segment := clock.segments[samples[0].Frame]
			for i, at := range track.Times {
				sample := samples[i]
				if clock.segments[sample.Frame] != segment {
					t.Fatalf("track %d crosses a cut", next-1)
				}
				if shift := at - clock.ms(sample.Frame); shift < -150 || shift > 150 {
					t.Fatalf("track %d sample %d moved by %d ms", next-1, i, shift)
				}
				if i > 0 && at < track.Times[i-1] || at < 0 || at > track.End {
					t.Fatalf("track %d has time %d after %v, ending at %d", next-1, at, track.Times[:i], track.End)
				}
				want := [3]float32{sample.Position.X, sample.Position.Y, sample.Position.Z}
				for axis := range want {
					if math.Abs(float64(track.Positions[i*3+axis])-float64(want[axis])) > 1 {
						t.Fatalf("track %d sample %d is at %v, want %v", next-1, i, track.Positions[i*3:i*3+3], want)
					}
				}
			}
			samples = samples[len(track.Times):]
			for _, cut := range timeline.Cuts {
				if track.Times[0] < cut.Time && track.End > cut.Time {
					t.Fatalf("track %d from %d to %d spans the cut at %d", next-1, track.Times[0], track.End, cut.Time)
				}
			}
			if track.End > timeline.Duration {
				t.Fatalf("track %d ends at %d, after the timeline", next-1, track.End)
			}
		}
	}
	if next != len(timeline.Tracks) {
		t.Fatalf("checked %d of %d tracks", next, len(timeline.Tracks))
	}

	// Boosting ends with the car, and nobody drives two cars at once. The game
	// can briefly record that at a kickoff, but not in the replays tested here.
	cars := make(map[int][]Track)
	for _, track := range timeline.Tracks {
		if track.Kind != "car" || track.Player == nil {
			continue
		}
		for _, other := range cars[*track.Player] {
			if track.Times[0] < other.End && other.Times[0] < track.End {
				t.Errorf("player %d has a car from %d to %d and another from %d to %d",
					*track.Player, track.Times[0], track.End, other.Times[0], other.End)
			}
		}
		cars[*track.Player] = append(cars[*track.Player], track)
	}
	boosting := make(map[int]bool)
	for i, boost := range timeline.Boost {
		boosting[boost.Player] = boost.Active
		if i+1 < len(timeline.Boost) && timeline.Boost[i+1].Time == boost.Time {
			continue
		}
		for player, active := range boosting {
			driving := false
			for _, car := range cars[player] {
				driving = driving || car.Times[0] <= boost.Time && (boost.Time < car.End || car.End == timeline.Duration)
			}
			if active && !driving {
				t.Errorf("player %d boosts without a car at %d", player, boost.Time)
			}
		}
	}

	// The last scoreboard line of everyone still present matches the header.
	match, err := replay.MatchData()
	if err != nil {
		t.Fatal(err)
	}
	for _, goal := range match.Goals {
		if int(goal.Frame) >= len(replay.Frames) {
			match.PlayerStats = nil // The header counts a goal that the frames do not.
		}
	}
	final := make(map[string]Stats)
	for _, stats := range timeline.Stats {
		final[timeline.Players[stats.Player].Name] = stats
	}
	for _, player := range match.PlayerStats {
		got, ok := final[player.Name]
		if ok && (got.Goals != int(player.Goals) || got.Assists != int(player.Assists) ||
			got.Saves != int(player.Saves) || got.Shots != int(player.Shots)) {
			t.Errorf("got final stats %+v, want %+v", got, player)
		}
	}
	for _, boost := range timeline.Boost {
		if boost.Amount < 0 || boost.Amount > 100 {
			t.Errorf("boost %+v is out of range", boost)
		}
	}

	// Pads alternate between taken and back, and only a taken one has a player. A
	// pad can be taken again only by a known player, whose pickup is new.
	taken := make(map[int]bool)
	for _, pickup := range timeline.Pickups {
		if pickup.Pad < 0 || pickup.Pad >= len(timeline.Pads) || len(timeline.Pads[pickup.Pad].Location) != 3 {
			t.Fatalf("pickup %+v refers to no pad", pickup)
		}
		if !pickup.Taken && (!taken[pickup.Pad] || pickup.Player != nil) ||
			pickup.Taken && taken[pickup.Pad] && pickup.Player == nil {
			t.Errorf("pad %d changes at %d to %v by %v while %v", pickup.Pad, pickup.Time, pickup.Taken, pickup.Player, taken[pickup.Pad])
		}
		if pickup.Player != nil && (*pickup.Player < 0 || *pickup.Player >= len(timeline.Players)) {
			t.Errorf("pickup %+v refers to no player", pickup)
		}
		taken[pickup.Pad] = pickup.Taken
	}

	for name, times := range eventTimes(timeline) {
		if !sort.IntsAreSorted(times) || len(times) > 0 && (times[0] < 0 || times[len(times)-1] > timeline.Duration) {
			t.Errorf("%s times are out of order or range: %v", name, times)
		}
	}
	if _, err := json.Marshal(timeline); err != nil {
		t.Error(err)
	}
}

func eventTimes(timeline *Timeline) map[string][]int {
	times := make(map[string][]int)
	value := reflect.ValueOf(*timeline)
	for i := 0; i < value.NumField(); i++ {
		list := value.Field(i)
		if list.Kind() != reflect.Slice {
			continue
		}
		for j := 0; j < list.Len(); j++ {
			if at := list.Index(j).FieldByName("Time"); at.IsValid() {
				name := value.Type().Field(i).Name
				times[name] = append(times[name], int(at.Int()))
			}
		}
	}
	return times
}

// interpolationErrors predicts each sample from its neighbors and returns the
// median distance from the real position, at the recorded and corrected times.
func interpolationErrors(replay *rocket.Replay, timeline *Timeline) (recorded, corrected float64) {
	clock := newFrameClock(replay.Frames)
	s := scanFrames(replay)
	trajectories, _ := replay.Trajectories()
	var before, after []float64
	next := 0
	for _, trajectory := range trajectories {
		end := s.tracked[trajectoryKey{trajectory.ActorID, trajectory.Instance}].end
		samples := trajectory.Samples
		for len(samples) > 0 && samples[len(samples)-1].Frame > end {
			samples = samples[:len(samples)-1]
		}
		for len(samples) > 0 {
			track := timeline.Tracks[next]
			next++
			for i := 1; i+1 < len(track.Times); i++ {
				a, b, c := samples[i-1], samples[i], samples[i+1]
				if a.LinearVelocity == nil || b.LinearVelocity == nil || c.LinearVelocity == nil {
					continue
				}
				if v := vector(*b.LinearVelocity); math.Sqrt(v[0]*v[0]+v[1]*v[1]+v[2]*v[2]) < 500 {
					continue
				}
				frames := [3]float64{clock.times[a.Frame], clock.times[b.Frame], clock.times[c.Frame]}
				if frames[2]-frames[0] > 0.25 {
					continue
				}
				before = append(before, hermiteError(a, b, c, frames))
				after = append(after, hermiteError(a, b, c, [3]float64{
					float64(track.Times[i-1]) / 1000, float64(track.Times[i]) / 1000, float64(track.Times[i+1]) / 1000,
				}))
			}
			samples = samples[len(track.Times):]
		}
	}
	return median(before), median(after)
}

func hermiteError(a, b, c rocket.PositionSample, times [3]float64) float64 {
	duration := times[2] - times[0]
	s := (times[1] - times[0]) / duration
	s2, s3 := s*s, s*s*s
	p, q, r := vector(a.Position), vector(b.Position), vector(c.Position)
	u, v := vector(*a.LinearVelocity), vector(*c.LinearVelocity)
	var sum float64
	for i := range p {
		predicted := (2*s3-3*s2+1)*p[i] + (3*s2-2*s3)*r[i] + ((s3-2*s2+s)*u[i]+(s3-s2)*v[i])*duration
		sum += (predicted - q[i]) * (predicted - q[i])
	}
	return math.Sqrt(sum)
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	return values[len(values)/2]
}

// A small match in which one car demolishes another, with the repeated spawns
// and out-of-order links found in real replays.
func TestBuildEvents(t *testing.T) {
	objects := []string{
		"Archetypes.Car.Car_Default", "TAGame.Default__PRI_TA", "Archetypes.Teams.Team0", "Archetypes.Teams.Team1",
		"Archetypes.CarComponents.CarComponent_Boost", "Archetypes.Ball.Ball_Default",
		"Engine.Pawn:PlayerReplicationInfo", "Engine.PlayerReplicationInfo:PlayerName",
		"Engine.PlayerReplicationInfo:Team", "Engine.PlayerReplicationInfo:UniqueId",
		"TAGame.CarComponent_TA:Vehicle", "TAGame.CarComponent_TA:ReplicatedActive",
		"TAGame.CarComponent_Boost_TA:ReplicatedBoostAmount", "TAGame.Car_TA:ReplicatedDemolish",
		"TAGame.RBActor_TA:ReplicatedRBState", "TAGame.Ball_TA:ReplicatedExplosionData", "TAGame.PRI_TA:MatchGoals",
	}
	index := make(map[string]int32)
	for i, object := range objects {
		index[object] = int32(i)
	}
	type actors = []rocket.ActorReplication
	spawn := func(id int32, object string) rocket.ActorReplication {
		kind := map[string]rocket.TrajectoryKind{objects[0]: rocket.TrajectoryKindCar, objects[5]: rocket.TrajectoryKindBall}
		return rocket.ActorReplication{ActorID: id, Spawn: &rocket.SpawnedActor{ObjectIndex: index[object], Kind: kind[object]}}
	}
	update := func(id int32, attribute string, value interface{}) rocket.ActorReplication {
		return rocket.ActorReplication{ActorID: id, Attributes: []rocket.AttributeUpdate{
			{ObjectIndex: index[attribute], Value: value},
		}}
	}
	link := func(id int32) rocket.ActiveActor { return rocket.ActiveActor{Active: true, ActorID: id} }
	none := rocket.ActiveActor{ActorID: -1}
	at := func(id int32, x float32) rocket.ActorReplication {
		return update(id, objects[14], rocket.RigidBodyState{
			Location: rocket.Vector3f{X: x}, Rotation: rocket.Quaternion{W: 1}, LinearVelocity: &rocket.Vector3f{},
		})
	}
	const car1, car2, boost, ball = 1, 2, 3, 4
	const player1, player2, blue, orange = 11, 12, 20, 21
	player := func(id, team int32, name string, account uint64) actors {
		return actors{
			spawn(id, objects[1]), update(id, objects[7], name), update(id, objects[8], link(team)),
			update(id, objects[9], rocket.UniqueID{SystemID: 1, RemoteID: account}),
		}
	}
	demo := update(car2, objects[13], rocket.Demolition{Attacker: link(car1), Victim: link(car2)})

	start := append(actors{
		spawn(car1, objects[0]), spawn(car2, objects[0]), spawn(ball, objects[5]), at(car1, 1), at(car2, 2), at(ball, 3),
		update(car2, objects[6], link(player2)),
		// The amount arrives before the component's car and the car's player.
		spawn(boost, objects[4]), update(boost, objects[12], byte(255)),
		spawn(blue, objects[2]), spawn(orange, objects[3]),
	}, append(player(player1, blue, "attacker", 1), player(player2, orange, "victim", 2)...)...)
	keyframe := append(actors{demo}, start...)

	replay := &rocket.Replay{Objects: objects, Frames: []rocket.NetworkFrame{
		{Time: 5, Actors: start},
		{Time: 5.1, Delta: 0.1, Actors: actors{update(boost, objects[10], link(car1)), at(car2, 3)}},
		{Time: 5.15, Delta: 0.05, Actors: actors{update(car1, objects[6], link(player1))}},
		{Time: 5.2, Delta: 0.05, Actors: actors{
			update(boost, objects[11], byte(1)), update(car2, objects[6], none), demo, at(car2, 4),
		}},
		{Time: 5.3, Delta: 0.1, Actors: append(keyframe, at(car2, 5))},
		{Time: 5.4, Delta: 0.1, Actors: actors{
			update(player2, objects[16], int32(1)), update(ball, objects[15], rocket.Explosion{}),
		}},
		{Time: 5.5, Delta: 0.1, Actors: actors{{ActorID: car2, Deleted: true}, {ActorID: player2, Deleted: true}, at(ball, 9)}},
		// The recording skips ahead, and the victim rejoins with new actors.
		{Time: 15.5, Actors: append(player(player2, orange, "victim", 2),
			spawn(car2, objects[0]), at(car2, 7), at(car1, 8), update(car2, objects[6], link(player2)))},
		{Time: 15.6, Delta: 0.1, Actors: actors{at(car2, 8), update(player2, objects[16], int32(2))}},
	}}
	timeline, err := Build(replay)
	if err != nil {
		t.Fatal(err)
	}
	checkTimeline(t, replay, timeline)

	var tracks []string
	for _, track := range timeline.Tracks {
		name := "-"
		if track.Player != nil {
			name = timeline.Players[*track.Player].Name
		}
		tracks = append(tracks, fmt.Sprintf("%s %s %v-%d", track.Kind, name, track.Times, track.End))
	}
	if want := []string{
		"car attacker [0 300]-500", "car attacker [500]-600", "car victim [0 100 200]-200", "ball - [0 300]-400",
		"car victim [500 600]-600",
	}; !reflect.DeepEqual(tracks, want) {
		t.Errorf("got tracks %q, want %q", tracks, want)
	}
	if want := []Cut{{Time: 500, Skipped: 10000}}; !reflect.DeepEqual(timeline.Cuts, want) {
		t.Errorf("got cuts %+v, want %+v", timeline.Cuts, want)
	}
	if want := []Demo{{Time: 200, Attacker: 0, Victim: 1}}; !reflect.DeepEqual(timeline.Demos, want) {
		t.Errorf("got demos %+v, want %+v", timeline.Demos, want)
	}
	if want := []Boost{
		{Time: 150, Player: 0, Amount: 100}, {Time: 200, Player: 0, Amount: 100, Active: true},
		{Time: 600, Player: 0, Amount: 86.7, Active: true},
	}; !reflect.DeepEqual(timeline.Boost, want) {
		t.Errorf("got boost %+v, want %+v", timeline.Boost, want)
	}
	if want := []Stats{
		{Time: 400, Player: 1, Goals: 1}, {Time: 500, Player: 1}, {Time: 600, Player: 1, Goals: 2},
	}; !reflect.DeepEqual(timeline.Stats, want) {
		t.Errorf("got stats %+v, want %+v", timeline.Stats, want)
	}
}

func TestBuildStatsUsesNewestLine(t *testing.T) {
	const old, rejoined = 0, 1
	id := &rocket.UniqueID{SystemID: 1, RemoteID: uint64(1)}
	for _, tt := range []struct {
		name string
		line []statChange // Of the player's second actor, which starts at frame 2.
		want []Stats
	}{
		{"scores at once", []statChange{{2, 0, 10}}, []Stats{{Time: 1000, Score: 50}, {Time: 2000, Score: 10}}},
		{"scores later", []statChange{{3, 0, 10}}, []Stats{{Time: 1000, Score: 50}, {Time: 2000}, {Time: 3000, Score: 10}}},
		{"never scores", nil, []Stats{{Time: 1000, Score: 50}, {Time: 2000}}},
		{"sends zeros", []statChange{{2, 0, 0}, {3, 1, 0}}, []Stats{{Time: 1000, Score: 50}, {Time: 2000}}},
		{"keeps the score", []statChange{{2, 0, 50}}, []Stats{{Time: 1000, Score: 50}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			actors := []*actor{{uniqueID: id, start: 0}, {uniqueID: id, start: 2}}
			s := &scan{players: actors, stats: map[*actor][]statChange{
				actors[old]: {{1, 0, 50}, {3, 0, 50}, {3, 1, 1}}, // Repeated after the player rejoined.
			}}
			if tt.line != nil {
				s.stats[actors[rejoined]] = tt.line
			}
			players := newRoster(&Timeline{})
			players.add(actors[old], nil)
			got := buildStats(s, players, &frameClock{times: []float64{0, 1, 2, 3}})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSampleTimes(t *testing.T) {
	// Each movement takes 50 ms at the car's speed. With shorter frames, the
	// corrected times run ahead of the recorded ones.
	fast := func(frames int) (samples []rocket.PositionSample) {
		for i := 0; i < frames; i++ {
			samples = append(samples, rocket.PositionSample{
				Frame: i, Position: rocket.Vector3f{X: float32(i) * 50}, LinearVelocity: &rocket.Vector3f{X: 1000},
			})
		}
		return samples
	}
	at := func(times ...float64) *frameClock { return &frameClock{times: times} }
	for _, tt := range []struct {
		name  string
		clock *frameClock
		want  []int
	}{
		{"no time at the start", at(0, 0, 0), []int{0, 0, 0}},
		{"no time after a cut", at(0.1, 0.1), []int{100, 100}},
		{"less than a millisecond", at(0.1, 0.1002, 0.1004), []int{100, 100, 100}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := sampleTimes(fast(len(tt.clock.times)), nil, tt.clock, len(tt.clock.times)-1)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("late estimates at the end", func(t *testing.T) {
		clock := at()
		for i := 0; i < 20; i++ {
			clock.times = append(clock.times, float64(i)*0.03)
		}
		got := sampleTimes(fast(20), nil, clock, 19)
		for i := 1; i < len(got); i++ {
			if step := got[i] - got[i-1]; step < 14 {
				t.Fatalf("got a step of %d ms at sample %d: %v", step, i, got)
			}
		}
		if got[10] <= 330 || got[19] != 570 {
			t.Fatalf("got times %v, want them to run late and end at 570", got)
		}

		// A repeated sample pulls the estimate back, but not before the last one.
		samples := fast(21)
		samples[11].Position = samples[10].Position
		clock.times = append(clock.times[:11], clock.times[10:]...)
		if got := sampleTimes(samples, nil, clock, 20); got[11] != got[10] {
			t.Fatalf("got times %v, want the repeated sample 11 at the time of sample 10", got)
		}
	})
}

// A demolished car and its boost component stay in the recording for a while,
// so a keyframe can repeat their state after the player has a new car.
func TestScanBoostEndsWithCar(t *testing.T) {
	const (
		vehicle, amount = "TAGame.CarComponent_TA:Vehicle", "TAGame.CarComponent_Boost_TA:ReplicatedBoostAmount"
		boosting        = "TAGame.CarComponent_TA:ReplicatedActive"
	)
	self := rocket.Demolition{
		Attacker: rocket.ActiveActor{ActorID: -1}, Victim: rocket.ActiveActor{Active: true, ActorID: 1},
	}
	player := &actor{isPlayer: true}
	s := newScan(&rocket.Replay{})
	addCar := func(car, component int32) {
		s.live[car] = &actor{spawn: &rocket.SpawnedActor{Kind: rocket.TrajectoryKindCar}, player: 9, vehicle: noActor}
		s.live[component] = &actor{
			spawn: &rocket.SpawnedActor{}, object: "CarComponent_Boost", player: noActor, vehicle: car,
		}
	}
	s.live[9] = player
	player.spawn, player.player, player.vehicle = &rocket.SpawnedActor{}, noActor, noActor
	update := func(frame int, id int32, attribute string, value interface{}) {
		s.update(frame, id, s.live[id], attribute, value)
	}
	finish := func(frame int) { s.link(); s.reportBoost(frame) }

	addCar(1, 2)
	update(0, 2, amount, byte(255))
	update(0, 2, boosting, byte(1))
	finish(0)
	update(1, 1, "TAGame.Car_TA:ReplicatedDemolish", self)
	finish(1)
	addCar(3, 4)
	update(2, 4, amount, byte(51))
	finish(2)
	update(3, 2, amount, byte(255))
	update(3, 2, boosting, byte(1))
	finish(3)
	s.remove(4, 2)
	finish(4)
	// The next car can also appear before the last one is gone.
	addCar(5, 6)
	update(5, 6, amount, byte(102))
	finish(5)
	s.remove(6, 3)
	finish(6)
	s.endBoost(6) // The remaining car is not boosting.

	players := newRoster(&Timeline{})
	players.add(player, nil)
	got := buildBoost(s.boost, players, &frameClock{times: []float64{0, 0.3, 2, 3, 4, 5, 6}})
	want := []Boost{
		{Amount: 100, Active: true}, {Time: 300, Amount: 90}, {Time: 2000, Amount: 20}, {Time: 5000, Amount: 40},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestScanBoostPickups(t *testing.T) {
	const (
		amount, boosting = "TAGame.CarComponent_Boost_TA:ReplicatedBoostAmount", "TAGame.CarComponent_TA:ReplicatedActive"
		unlimited        = "TAGame.CarComponent_Boost_TA:UnlimitedBoostRefCount"
		older, newer     = "TAGame.VehiclePickup_TA:ReplicatedPickupData", "TAGame.VehiclePickup_TA:NewReplicatedPickupData"
	)
	const car, component, driver, pad, item = 0, 1, 2, 3, 4
	type update struct {
		frame     int
		id        int32
		attribute string
		value     interface{}
	}
	id, noCar := int32(car), int32(noActor)
	taken := rocket.Pickup{Instigator: &id, PickedUp: true}
	for _, tt := range []struct {
		name    string
		updates []update // After the car starts boosting with 60 at frame 0.
		want    []Boost  // After that first change.
	}{
		{"released", []update{{9, component, amount, byte(76)}, {9, component, boosting, byte(2)}},
			[]Boost{{900, 0, 29.8, false}}},
		{"refilled", []update{{3, pad, older, taken}, {3, component, amount, byte(255)}},
			[]Boost{{300, 0, 50, true}, {300, 0, 100, true}}},
		{"refilled in a newer replay", []update{
			{3, pad, newer, rocket.PickupNew{Instigator: &id, PickedUp: 7}}, {3, component, amount, byte(255)},
		}, []Boost{{300, 0, 50, true}, {300, 0, 100, true}}},
		{"repeated after no car", []update{
			{3, pad, newer, rocket.PickupNew{Instigator: &id, PickedUp: 7}}, {3, component, amount, byte(255)},
			{4, pad, newer, rocket.PickupNew{Instigator: &noCar, PickedUp: 7}},
			{6, pad, newer, rocket.PickupNew{Instigator: &id, PickedUp: 7}},
		}, []Boost{{300, 0, 50, true}, {300, 0, 100, true}}},
		{"taken again", []update{
			{3, pad, newer, rocket.PickupNew{Instigator: &id, PickedUp: 7}}, {3, component, amount, byte(255)},
			{4, pad, newer, rocket.PickupNew{Instigator: &noCar, PickedUp: 7}},
			{6, pad, newer, rocket.PickupNew{Instigator: &id, PickedUp: 9}},
		}, []Boost{{300, 0, 50, true}, {300, 0, 100, true}, {600, 0, 90, true}, {600, 0, 100, true}}},
		{"amount arrives later", []update{{3, pad, older, taken}, {4, component, amount, byte(255)}},
			[]Boost{{400, 0, 46.7, true}, {400, 0, 100, true}}},
		{"higher amount arrives three frames later", []update{{3, pad, older, taken}, {6, component, amount, byte(255)}},
			[]Boost{{600, 0, 40, true}, {600, 0, 100, true}}},
		{"higher amount arrives too late", []update{{3, pad, older, taken}, {7, component, amount, byte(255)}},
			[]Boost{{300, 0, 50, true}, {300, 0, 60, true}, {700, 0, 100, true}}},
		{"lower amount three frames later", []update{{3, pad, older, taken}, {6, component, amount, byte(128)}},
			[]Boost{{300, 0, 50, true}, {300, 0, 60, true}, {600, 0, 50.2, true}}},
		{"boost ends three frames later", []update{
			{3, pad, older, taken}, {6, component, amount, byte(255)}, {6, component, boosting, byte(2)},
		}, []Boost{{300, 0, 50, true}, {300, 0, 60, true}, {600, 0, 100, false}}},
		{"small refill below the last amount", []update{{9, pad, older, taken}, {9, component, amount, byte(102)}},
			[]Boost{{900, 0, 30, true}, {900, 0, 40, true}}},
		{"refilled to the last amount", []update{
			{3, pad, older, taken}, {9, component, amount, byte(102)}, {9, component, boosting, byte(2)},
		}, []Boost{{300, 0, 50, true}, {300, 0, 60, true}, {900, 0, 40, false}}},
		{"boost starts before the amount arrives", []update{
			{2, component, boosting, byte(2)}, {2, component, amount, byte(102)},
			{3, pad, older, taken}, {3, component, boosting, byte(3)}, {4, component, amount, byte(255)},
		}, []Boost{{200, 0, 40, false}, {300, 0, 40, true}, {400, 0, 36.7, true}, {400, 0, 100, true}}},
		{"boost ends with the pickup", []update{{3, pad, older, taken}, {3, component, boosting, byte(2)}},
			[]Boost{{300, 0, 50, true}, {300, 0, 60, false}}},
		{"pickup without a refill", []update{
			{3, pad, older, taken}, {6, component, boosting, byte(1)}, // The second one is repeated at a keyframe.
			{9, component, amount, byte(76)}, {9, component, boosting, byte(2)},
		}, []Boost{{900, 0, 29.8, false}}},
		{"car is lost in the same frame", []update{
			{3, pad, older, taken},
			{3, car, "TAGame.Car_TA:ReplicatedDemolishExtended", rocket.DemolitionExtended{SelfDemolish: true}},
		}, []Boost{{300, 0, 50, false}}},
		{"car is lost a frame later", []update{
			{3, pad, older, taken},
			{4, car, "TAGame.Car_TA:ReplicatedDemolishExtended", rocket.DemolitionExtended{SelfDemolish: true}},
		}, []Boost{{400, 0, 46.7, false}}},
		{"repeated at a keyframe", []update{
			{3, pad, older, taken}, {3, component, amount, byte(255)}, {6, pad, older, taken}, {6, component, amount, byte(255)},
		}, []Boost{{300, 0, 50, true}, {300, 0, 100, true}}},
		{"unlimited", []update{
			{0, component, unlimited, int32(1)}, {3, pad, older, taken}, {3, component, amount, byte(255)},
		}, []Boost{{300, 0, 60, true}, {300, 0, 100, true}}},
		{"another item", []update{{3, item, older, taken}}, nil},
		{"without a pickup", []update{{9, component, amount, byte(255)}}, []Boost{{900, 0, 100, true}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newScan(&rocket.Replay{Objects: []string{
				car: "Car", component: "CarComponent_Boost", driver: "PRI",
				pad: "VehiclePickup_Boost_TA_1", item: "VehiclePickup_Item_TA_1",
			}})
			for id := int32(car); id <= item; id++ {
				s.spawn(0, 11, id, &rocket.SpawnedActor{ObjectIndex: id})
			}
			s.live[car].spawn.Kind, s.live[car].player = rocket.TrajectoryKindCar, driver
			s.live[component].vehicle, s.live[driver].isPlayer = car, true
			updates := append([]update{{0, component, amount, byte(153)}, {0, component, boosting, byte(1)}}, tt.updates...)
			clock := &frameClock{}
			for frame := 0; frame < 12; frame++ {
				for _, u := range updates {
					if u.frame == frame {
						s.update(frame, u.id, s.live[u.id], u.attribute, u.value)
					}
				}
				s.link()
				s.reportBoost(frame)
				clock.times = append(clock.times, float64(frame)/10)
			}
			s.markRefills()
			players := newRoster(&Timeline{})
			players.add(s.live[driver], nil)
			got := buildBoost(s.boost, players, clock)
			if want := append([]Boost{{0, 0, 60, true}}, tt.want...); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

// standardPads are the X and Y of the boost pads in most arenas.
var standardPads = [][2]float64{
	{3584, 0}, {-3584, 0}, {3072, 4096}, {-3072, 4096}, {3072, -4096}, {-3072, -4096},
	{0, -4240}, {-1792, -4184}, {1792, -4184}, {-940, -3308}, {940, -3308}, {0, -2816}, {-3584, -2484}, {3584, -2484},
	{-1788, -2300}, {1788, -2300}, {-2048, -1036}, {0, -1024}, {2048, -1036}, {-1024, 0}, {1024, 0}, {-2048, 1036},
	{0, 1024}, {2048, 1036}, {-1788, 2300}, {1788, 2300}, {-3584, 2484}, {3584, 2484}, {0, 2816}, {-940, 3310},
	{940, 3308}, {0, 4240}, {-1792, 4184}, {1792, 4184},
}

func TestBuildPadsReplays(t *testing.T) {
	for _, tt := range []struct {
		name string
		pads int
	}{{"first", 28}, {"second", 34}, {"third", 34}, {"boxcars/ClearedHonorDuel", 34}, {"boxcars/d52eb", 34}} {
		t.Run(tt.name, func(t *testing.T) {
			replay, err := parsers.ParseFile("../samples/"+tt.name+".replay", parsers.ParseOptions{DecodeNetwork: true})
			if err != nil {
				t.Fatal(err)
			}
			timeline, err := Build(replay)
			if err != nil {
				t.Fatal(err)
			}
			if len(timeline.Pads) != tt.pads {
				t.Fatalf("got %d pads, want %d", len(timeline.Pads), tt.pads)
			}
			found := make(map[int]string)
			for _, pad := range timeline.Pads {
				nearest, distance := -1, math.Inf(1)
				for i, at := range standardPads {
					if d := math.Hypot(at[0]-float64(pad.Location[0]), at[1]-float64(pad.Location[1])); d < distance {
						nearest, distance = i, d
					}
				}
				if distance > 350 {
					t.Errorf("pad %s at %v is %.0f from the nearest one", pad.Name, pad.Location, distance)
				}
				if other, ok := found[nearest]; ok {
					t.Errorf("pads %s and %s are both at %v", other, pad.Name, standardPads[nearest])
				}
				found[nearest] = pad.Name
			}
			for _, pickup := range timeline.Pickups {
				if pickup.Taken && pickup.Player == nil {
					t.Errorf("pickup %+v has no player", pickup)
				}
			}
		})
	}
}

// A pad whose actor is replaced without a state comes back, which can be long
// before the next state.
func TestBuildPadsBackWithNewActor(t *testing.T) {
	replay, err := parsers.ParseFile("../samples/boxcars/7083.replay", parsers.ParseOptions{DecodeNetwork: true})
	if err != nil {
		t.Fatal(err)
	}
	timeline, err := Build(replay)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, pickup := range timeline.Pickups {
		if timeline.Pads[pickup.Pad].Name == "VehiclePickup_Boost_TA_24" && pickup.Time > 58000 && pickup.Time < 120000 {
			got = append(got, fmt.Sprint(pickup.Time, " ", pickup.Taken))
		}
	}
	if want := []string{"58411 false", "58633 true", "61288 false", "115675 true", "119691 false"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBuildPads(t *testing.T) {
	const newer, older = "TAGame.VehiclePickup_TA:NewReplicatedPickupData", "TAGame.VehiclePickup_TA:ReplicatedPickupData"
	const car, ann, pad, other, again, cat, ball, stranger = 0, 1, 2, 3, 4, 5, 6, 7
	type update struct {
		frame int
		id    int32
		value interface{}
	}
	takenBy := func(id int32, count byte) rocket.PickupNew { return rocket.PickupNew{Instigator: &id, PickedUp: count} }
	back := rocket.PickupNew{PickedUp: 255}
	olderBy := func(id int32) rocket.Pickup { return rocket.Pickup{Instigator: &id, PickedUp: true} }
	olderBack := rocket.Pickup{PickedUp: true}
	first, second := 0, 1
	at := func(x int) []Pad { return []Pad{{"VehiclePickup_Boost_TA_1", []int{x, 0, 17}}} }
	for _, tt := range []struct {
		name     string
		spawns   map[int32]int // Actors that spawn later, by frame. Cars spawn after the updates, and a stranger takes over the car.
		handover int           // The frame in which cat takes over the car, if any.
		updates  []update
		pads     []Pad
		want     []Pickup
	}{
		{"taken and back", nil, 0, []update{{0, pad, back}, {2, pad, takenBy(car, 1)}, {6, pad, back}},
			at(200), []Pickup{{200, 0, true, &first}, {600, 0, false, nil}}},
		{"older replay", nil, 0, []update{{2, pad, olderBy(car)}, {6, pad, olderBack}},
			at(200), []Pickup{{200, 0, true, &first}, {600, 0, false, nil}}},
		{"older replay after a goal replay", nil, 0, []update{
			{2, pad, olderBy(car)}, {4, pad, olderBy(-1)}, {5, pad, olderBack}, {7, pad, olderBy(car)},
		}, at(450), []Pickup{{200, 0, true, &first}, {500, 0, false, nil}, {700, 0, true, &first}}},
		{"repeated at a keyframe", nil, 0, []update{{2, pad, takenBy(car, 1)}, {4, pad, takenBy(car, 1)}, {6, pad, back}},
			at(200), []Pickup{{200, 0, true, &first}, {600, 0, false, nil}}},
		{"repeated after no car", nil, 0, []update{
			{2, pad, takenBy(car, 1)}, {3, pad, takenBy(-1, 1)}, {4, pad, takenBy(car, 1)}, {6, pad, back},
		}, at(200), []Pickup{{200, 0, true, &first}, {600, 0, false, nil}}},
		{"taken again without coming back", nil, 0, []update{{2, pad, takenBy(car, 1)}, {6, pad, takenBy(car, 3)}},
			at(400), []Pickup{{200, 0, true, &first}, {600, 0, true, &first}}},
		{"repeated by a new actor", map[int32]int{again: 4}, 0,
			[]update{{2, pad, takenBy(car, 1)}, {4, again, takenBy(car, 1)}, {6, again, back}},
			at(200), []Pickup{{200, 0, true, &first}, {600, 0, false, nil}}},
		{"new actor without the car", map[int32]int{again: 4}, 0,
			[]update{{2, pad, takenBy(car, 1)}, {4, again, takenBy(-1, 1)}, {5, again, back}},
			at(200), []Pickup{{200, 0, true, &first}, {500, 0, false, nil}}},
		{"new actor with an old count", map[int32]int{again: 4}, 0,
			[]update{{2, pad, takenBy(car, 1)}, {3, pad, back}, {4, again, takenBy(-1, 1)}, {5, again, back}},
			at(200), []Pickup{{200, 0, true, &first}, {300, 0, false, nil}}},
		{"new actor without a state", map[int32]int{again: 4}, 0, []update{{2, pad, olderBy(car)}},
			at(200), []Pickup{{200, 0, true, &first}, {400, 0, false, nil}}},
		{"averaged over pickups", nil, 0, []update{{2, pad, takenBy(car, 1)}, {3, pad, back}, {8, pad, takenBy(car, 3)}},
			at(500), []Pickup{{200, 0, true, &first}, {300, 0, false, nil}, {800, 0, true, &first}}},
		{"first seen taken", map[int32]int{again: 8}, 0,
			[]update{{2, pad, takenBy(car, 1)}, {3, pad, back}, {8, again, takenBy(car, 1)}},
			at(200), []Pickup{{200, 0, true, &first}, {300, 0, false, nil}, {800, 0, true, &first}}},
		{"only seen taken", map[int32]int{pad: 8}, 0, []update{{8, pad, takenBy(car, 1)}},
			at(800), []Pickup{{800, 0, true, &first}}},
		{"car spawns later in the frame", map[int32]int{car: 2}, 0, []update{{2, pad, takenBy(car, 1)}},
			at(200), []Pickup{{200, 0, true, &first}}},
		{"another driver later", nil, 4, []update{{2, pad, takenBy(car, 1)}, {3, pad, back}, {6, pad, takenBy(car, 3)}},
			at(400), []Pickup{{200, 0, true, &first}, {300, 0, false, nil}, {600, 0, true, &second}}},
		{"taken again by someone unknown", map[int32]int{stranger: 4}, 0, []update{{2, pad, takenBy(car, 1)}, {6, pad, takenBy(car, 3)}},
			at(400), []Pickup{{200, 0, true, &first}}},
		{"the ID of a ball", nil, 0, []update{{2, pad, takenBy(ball, 1)}}, []Pad{}, []Pickup{}},
		{"another item", nil, 0, []update{{2, other, takenBy(car, 1)}}, []Pad{}, []Pickup{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newScan(&rocket.Replay{Objects: []string{
				car: "Car", ann: "PRI", pad: "Stadium_P.TheWorld:PersistentLevel.VehiclePickup_Boost_TA_1",
				other: "Stadium_P.TheWorld:PersistentLevel.VehiclePickup_Item_TA_1", again: "unused", cat: "PRI", ball: "Ball",
				stranger: "PRI",
			}})
			var samples []rocket.PositionSample
			for frame := 0; frame < 10; frame++ {
				samples = append(samples, rocket.PositionSample{Frame: frame, Position: rocket.Vector3f{X: float32(frame * 100), Z: 17}})
			}
			spawn := func(frame int, id int32) {
				object := id
				if id == again {
					s.remove(frame, pad)
					object = pad
				}
				spawned := &rocket.SpawnedActor{ObjectIndex: object}
				switch id {
				case car:
					spawned.Kind = rocket.TrajectoryKindCar
				case ball:
					spawned.Kind = rocket.TrajectoryKindBall
				}
				s.spawn(frame, 9, id, spawned)
				switch id {
				case car:
					s.live[car].player = ann
				case ann, cat, stranger:
					s.live[id].isPlayer = true
				}
			}
			for frame := 0; frame < 10; frame++ {
				for id := int32(car); id <= stranger; id++ {
					if at, later := tt.spawns[id]; id != car && (frame == 0 && !later && id != again || later && frame == at) {
						spawn(frame, id)
					}
				}
				if at, later := tt.spawns[car]; frame == 0 && !later {
					spawn(frame, car)
				} else if later && frame < at {
					s.live[car] = nil
					delete(s.live, car)
				}
				for _, u := range tt.updates {
					if u.frame == frame {
						attribute := newer
						if _, ok := u.value.(rocket.Pickup); ok {
							attribute = older
						}
						s.update(frame, u.id, s.live[u.id], attribute, u.value)
					}
				}
				if at, later := tt.spawns[car]; later && frame == at {
					spawn(frame, car)
				}
				if tt.handover != 0 && frame == tt.handover {
					s.live[car].player = cat
				}
				if at, later := tt.spawns[stranger]; later && frame == at {
					s.live[car].player = stranger // Someone who is not in the roster.
				}
				s.endPadFrame(frame)
				s.link()
			}
			clock := &frameClock{}
			for frame := 0; frame < 10; frame++ {
				clock.times = append(clock.times, float64(frame)/10)
			}
			players := newRoster(&Timeline{})
			players.add(s.live[ann], nil)
			players.add(s.live[cat], nil)
			tracked := s.tracked[trajectoryKey{car, 0}]
			pads, pickups := buildPads(s, []rocket.ActorTrajectory{{ActorID: car, Samples: samples}, {ActorID: ball, Samples: samples}}, players, clock)
			if !reflect.DeepEqual(pads, tt.pads) || !reflect.DeepEqual(pickups, tt.want) {
				t.Fatalf("got %+v and %+v, want %+v and %+v", pads, pickups, tt.pads, tt.want)
			}
			if tracked == nil {
				t.Fatal("the car never spawned")
			}
		})
	}
}

func ptr[T any](value T) *T { return &value }

func TestScanCarries(t *testing.T) {
	const football, rugby = "TAGame.SpecialPickup_Football_TA:WeldedBall", "TAGame.SpecialPickup_Rugby_TA:bBallWelded"
	const vehicle = "TAGame.CarComponent_TA:Vehicle"
	const ball, car, other, component, second = 0, 1, 2, 3, 4
	type update struct {
		frame     int
		id        int32
		attribute string
		value     interface{}
	}
	type span struct {
		start, end int
		car        int32
	}
	held, none := rocket.ActiveActor{Active: true, ActorID: ball}, rocket.ActiveActor{ActorID: -1}
	demolished := rocket.DemolitionExtended{SelfDemolish: true}
	for _, tt := range []struct {
		name    string
		updates []update
		removed int32 // Removed in frame 6, unless it is the ball.
		want    []span
	}{
		{"football", []update{{2, component, football, held}, {5, component, football, none}}, 0, []span{{2, 4, car}}},
		{"rugby", []update{{2, component, rugby, true}, {5, component, rugby, false}}, 0, []span{{2, 4, car}}},
		{"twice", []update{
			{1, component, rugby, true}, {3, component, rugby, false}, {5, component, rugby, true}, {7, component, rugby, false},
		}, 0, []span{{1, 2, car}, {5, 6, car}}},
		{"repeated at a keyframe", []update{{2, component, rugby, true}, {5, component, rugby, true}}, 0, []span{{2, 9, car}}},
		{"car arrives later", []update{
			{0, component, vehicle, none}, {2, component, football, held}, {4, component, vehicle, rocket.ActiveActor{Active: true, ActorID: car}},
		}, 0, []span{{4, 9, car}}},
		{"taken by another car", []update{{2, component, football, held}, {5, second, football, held}}, 0, []span{{2, 4, car}, {5, 9, other}}},
		{"car demolished", []update{{2, component, rugby, true}, {5, car, "TAGame.Car_TA:ReplicatedDemolishExtended", demolished}}, 0, []span{{2, 4, car}}},
		{"ball explodes", []update{{2, component, rugby, true}, {5, ball, "TAGame.Ball_TA:ReplicatedExplosionData", nil}}, 0, []span{{2, 4, car}}},
		{"component removed", []update{{2, component, rugby, true}}, component, []span{{2, 5, car}}},
		{"car removed", []update{{2, component, rugby, true}}, car, []span{{2, 5, car}}},
		{"unknown ball", []update{{2, component, football, rocket.ActiveActor{Active: true, ActorID: 99}}}, 0, nil},
		{"not a ball", []update{{2, component, football, rocket.ActiveActor{Active: true, ActorID: other}}}, 0, nil},
		{"attached and released in a frame", []update{{2, component, rugby, true}, {2, component, rugby, false}}, 0, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newScan(&rocket.Replay{Objects: []string{"Ball", "Car", "Car", "Pickup", "Pickup"}})
			for id := int32(ball); id <= second; id++ {
				s.spawn(0, 9, id, &rocket.SpawnedActor{ObjectIndex: id})
			}
			carried := s.live[ball]
			carried.spawn.Kind = rocket.TrajectoryKindBall
			cars := map[*actor]int32{s.live[car]: car, s.live[other]: other}
			for current := range cars {
				current.spawn.Kind = rocket.TrajectoryKindCar
			}
			s.live[component].vehicle, s.live[second].vehicle = car, other
			for frame := 0; frame < 10; frame++ {
				for _, u := range tt.updates {
					if u.frame == frame {
						s.update(frame, u.id, s.live[u.id], u.attribute, u.value)
					}
				}
				if frame == 6 && tt.removed != ball {
					s.remove(frame, tt.removed)
				}
				s.reportCarries(frame)
			}
			var got []span
			for _, c := range s.carries[carried] {
				got = append(got, span{c.start, c.end, cars[c.car]})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestScanCarriesByActorOrder(t *testing.T) {
	const ball, car, component, football, rugby, vehicle = 0, 1, 2, 3, 4, 5
	objects := []string{
		"Ball", "Car", "Pickup", "TAGame.SpecialPickup_Football_TA:WeldedBall", "TAGame.SpecialPickup_Rugby_TA:bBallWelded",
		"TAGame.CarComponent_TA:Vehicle",
	}
	for _, weld := range []rocket.AttributeUpdate{
		{ObjectIndex: football, Value: rocket.ActiveActor{Active: true, ActorID: ball}}, {ObjectIndex: rugby, Value: true},
	} {
		actors := []rocket.ActorReplication{
			{ActorID: ball, Spawn: &rocket.SpawnedActor{ObjectIndex: ball, Kind: rocket.TrajectoryKindBall}},
			{ActorID: car, Spawn: &rocket.SpawnedActor{ObjectIndex: car, Kind: rocket.TrajectoryKindCar}},
			{ActorID: component, Spawn: &rocket.SpawnedActor{ObjectIndex: component}, Attributes: []rocket.AttributeUpdate{
				weld, {ObjectIndex: vehicle, Value: rocket.ActiveActor{Active: true, ActorID: car}},
			}},
		}
		for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			first := rocket.NetworkFrame{Actors: []rocket.ActorReplication{actors[order[0]], actors[order[1]], actors[order[2]]}}
			s := scanFrames(&rocket.Replay{Objects: objects, Frames: []rocket.NetworkFrame{first, {}, {}}})
			want := []carry{{0, 2, s.live[car]}}
			if got := s.carries[s.live[ball]]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s in order %v: got %v, want %v", objects[weld.ObjectIndex], order, got, want)
			}
		}

		// A new ball with the same ID is not attached.
		welded := actors[component]
		start := []rocket.ActorReplication{actors[ball], actors[car], {ActorID: component, Spawn: welded.Spawn}}
		replaced := []rocket.ActorReplication{
			{ActorID: component, Attributes: welded.Attributes}, {ActorID: ball, Deleted: true}, actors[ball],
		}
		s := scanFrames(&rocket.Replay{Objects: objects, Frames: []rocket.NetworkFrame{{Actors: start}, {Actors: replaced}, {}}})
		if len(s.tracked) != 3 || len(s.carries) != 0 {
			t.Errorf("%s of a replaced ball: got %d cars and balls with carries %v", objects[weld.ObjectIndex], len(s.tracked), s.carries)
		}
	}
}

func TestBuildCarriedBallMovesWithCar(t *testing.T) {
	const ball, car, other, component, second = 0, 1, 2, 3, 4
	const state, weld, vehicle, explosion = 5, 6, 7, 8
	objects := []string{
		"Ball", "Car", "Car", "Pickup", "Pickup", "TAGame.RBActor_TA:ReplicatedRBState",
		"TAGame.SpecialPickup_Football_TA:WeldedBall", "TAGame.CarComponent_TA:Vehicle", "TAGame.Ball_TA:ReplicatedExplosionData",
	}
	update := func(id, attribute int32, value interface{}) rocket.ActorReplication {
		return rocket.ActorReplication{ActorID: id, Attributes: []rocket.AttributeUpdate{{ObjectIndex: attribute, Value: value}}}
	}
	link := func(id int32) rocket.ActiveActor { return rocket.ActiveActor{Active: true, ActorID: id} }
	at := func(id int32, x, speed float32) rocket.ActorReplication {
		body := rocket.RigidBodyState{Sleeping: speed == 0, Location: rocket.Vector3f{X: x}, Rotation: rocket.Quaternion{W: 1}}
		if speed != 0 {
			body.LinearVelocity = &rocket.Vector3f{X: speed}
		}
		return update(id, state, body)
	}
	attach := func(id int32) rocket.ActorReplication { return update(id, weld, link(ball)) }
	release := update(component, weld, rocket.ActiveActor{ActorID: -1})
	type frame struct {
		time   float32
		actors []rocket.ActorReplication
		cut    bool // Whether the recording skips to this frame.
	}
	type actors = []rocket.ActorReplication
	for _, tt := range []struct {
		name   string
		frames []frame
		ball   []int    // The X of its samples.
		same   [][3]int // The car, its sample, and the ball's sample that must have the same time.
	}{
		{
			// The car needed only half of the recorded time for its second sample.
			"released", []frame{
				{time: 0, actors: actors{at(ball, 200, 0), at(car, 0, 2200)}},
				{time: 0.2, actors: actors{attach(component), at(car, 200, 2200)}},
				{time: 0.3, actors: actors{at(car, 400, 2200)}},
				{time: 0.4, actors: actors{release, at(car, 600, 2200), at(ball, 650, 2200)}},
				{time: 0.5, actors: actors{at(car, 800, 2200), at(ball, 850, 2200)}},
			}, []int{200, 200, 400, 650, 850}, [][3]int{{car, 1, 1}, {car, 2, 2}},
		},
		{
			"held until the end", []frame{
				{time: 0, actors: actors{at(ball, 200, 0), at(car, 0, 2200)}},
				{time: 0.2, actors: actors{attach(component), at(car, 200, 2200)}},
				{time: 0.3, actors: actors{at(car, 400, 2200)}},
			}, []int{200, 200, 400}, [][3]int{{car, 1, 1}, {car, 2, 2}},
		},
		{
			// The first car needed longer than recorded for its second sample, so
			// that comes after the first sample of the second car.
			"handed to another car", []frame{
				{time: 0, actors: actors{attach(component), at(car, 0, 2000)}},
				{time: 0.1, actors: actors{at(car, 400, 2000)}},
				{time: 0.12, actors: actors{attach(second), at(other, 400, 2000)}},
				{time: 0.3, actors: actors{at(other, 760, 2000)}},
				{time: 0.4, actors: actors{at(other, 960, 2000)}},
			}, []int{0, 400, 760, 960}, [][3]int{{car, 0, 0}, {car, 1, 1}, {other, 1, 2}, {other, 2, 3}},
		},
		{
			// The second car stands still, so its only sample is too early.
			"handed to a standing car", []frame{
				{time: 0, actors: actors{attach(component), at(car, 0, 2000)}},
				{time: 0.1, actors: actors{at(car, 400, 2000)}},
				{time: 0.12, actors: actors{attach(second), at(other, 520, 0)}},
				{time: 0.3},
				{time: 0.4},
			}, []int{0, 400, 520}, [][3]int{{car, 0, 0}, {car, 1, 1}},
		},
		{
			// The car sent its position before it got the ball.
			"taken by a standing car", []frame{
				{time: 0, actors: actors{at(ball, 650, 900), at(car, 500, 0)}},
				{time: 0.1},
				{time: 0.2, actors: actors{attach(component)}},
				{time: 0.3},
				{time: 0.9, actors: actors{at(car, 600, 1000)}},
				{time: 1, actors: actors{at(car, 700, 1000)}},
			}, []int{650, 500, 600, 700}, [][3]int{{car, 1, 2}, {car, 2, 3}},
		},
		{
			// The car's last sample is from before the pickup, but its corrected
			// time is after it.
			"taken just after the last sample", []frame{
				{time: 0, actors: actors{at(ball, 650, 0), at(car, 0, 2000)}},
				{time: 0.1, actors: actors{at(car, 400, 2000)}},
				{time: 0.12, actors: actors{attach(component)}},
				{time: 0.4},
			}, []int{650, 400}, [][3]int{{car, 1, 1}},
		},
		{
			// The update after the cut belongs to another track.
			"taken just before a cut", []frame{
				{time: 0, actors: actors{at(ball, 350, 0), at(car, 0, 2000)}},
				{time: 0.1, actors: actors{at(car, 200, 2000)}},
				{time: 0.12, actors: actors{attach(component)}},
				{time: 0.4},
				{time: 10.4, actors: actors{at(car, 900, 2000)}, cut: true},
				{time: 10.5, actors: actors{at(car, 1100, 2000)}},
			}, []int{350, 200}, nil,
		},
		{
			// The car reaches its last carried position after the ball is gone.
			"ball explodes", []frame{
				{time: 0, actors: actors{attach(component), at(car, 0, 2000)}},
				{time: 0.1, actors: actors{at(car, 400, 2000)}},
				{time: 0.12, actors: actors{update(ball, explosion, nil), at(car, 440, 2000)}},
				{time: 0.4, actors: actors{at(car, 1000, 2000)}},
			}, []int{0, 400}, [][3]int{{car, 0, 0}, {car, 1, 1}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			replay := &rocket.Replay{Objects: objects}
			var previous float32
			for _, f := range tt.frames {
				delta := f.time - previous
				if f.cut {
					delta = 0
				}
				replay.Frames = append(replay.Frames, rocket.NetworkFrame{Time: f.time, Delta: delta, Actors: f.actors})
				previous = f.time
			}
			var start actors
			for id := int32(ball); id <= second; id++ {
				kinds := map[int32]rocket.TrajectoryKind{ball: rocket.TrajectoryKindBall, car: rocket.TrajectoryKindCar, other: rocket.TrajectoryKindCar}
				start = append(start, rocket.ActorReplication{ActorID: id, Spawn: &rocket.SpawnedActor{ObjectIndex: id, Kind: kinds[id]}})
			}
			start = append(start, update(component, vehicle, link(car)), update(second, vehicle, link(other)))
			replay.Frames[0].Actors = append(start, replay.Frames[0].Actors...)

			timeline, err := Build(replay)
			if err != nil {
				t.Fatal(err)
			}
			carried := timeline.Tracks[0]
			var positions []int
			for i := range carried.Times {
				positions = append(positions, carried.Positions[3*i])
			}
			if carried.Kind != "ball" || !reflect.DeepEqual(positions, tt.ball) {
				t.Fatalf("got %s positions %v, want %v", carried.Kind, positions, tt.ball)
			}
			if !sort.IntsAreSorted(carried.Times) {
				t.Errorf("ball times %v are not in order", carried.Times)
			}
			for _, same := range tt.same {
				if car := timeline.Tracks[same[0]]; carried.Times[same[2]] != car.Times[same[1]] {
					t.Errorf("got ball times %v and times %v of car %d", carried.Times, car.Times, same[0])
				}
			}
		})
	}
}

func TestSampleTimesKeepsCarriedTimes(t *testing.T) {
	clock := &frameClock{times: []float64{0, 0.1, 0.2, 0.3, 0.4}, segments: make([]int, 5)}
	samples := make([]rocket.PositionSample, 5)
	for i := range samples {
		samples[i] = rocket.PositionSample{Frame: i}
	}
	for _, tt := range []struct {
		carried map[int]int
		want    []int
	}{
		{map[int]int{2: 170, 3: 260}, []int{0, 100, 170, 260, 362}},
		{map[int]int{2: 90}, []int{0, 90, 90, 200, 305}},    // An earlier sample makes way.
		{map[int]int{4: 450}, []int{0, 100, 200, 300, 450}}, // After the end of the track.
	} {
		if got := sampleTimes(samples, tt.carried, clock, 4); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("carried %v: got %v, want %v", tt.carried, got, tt.want)
		}
	}
}

func TestAddCarries(t *testing.T) {
	samples := func(x float32, frames ...int) []rocket.PositionSample {
		var list []rocket.PositionSample
		for _, frame := range frames {
			list = append(list, rocket.PositionSample{Frame: frame, Position: rocket.Vector3f{X: x}})
		}
		return list
	}
	first, second := &actor{}, &actor{}
	clock := &frameClock{segments: make([]int, 12)}
	for frame := range clock.segments {
		clock.times = append(clock.times, float64(frame)/100)
	}
	carriers := map[*actor]movement{
		first:  {samples(1, 0, 2, 4, 6, 8), []int{0, 20, 40, 60, 80}},
		second: {samples(2, 1, 5, 7, 9, 11), []int{10, 50, 70, 90}}, // The last sample is not in a track.
	}
	ball := samples(0, 0, 1, 4, 10)
	got, times := addCarries(ball, []carry{{2, 5, first}, {7, 11, second}}, carriers, clock)
	var order []string
	for _, sample := range got {
		order = append(order, fmt.Sprintf("%d:%v", sample.Frame, sample.Position.X))
	}
	if want := []string{"0:0", "1:0", "2:1", "4:0", "7:2", "9:2", "10:0"}; !reflect.DeepEqual(order, want) {
		t.Errorf("got samples %v, want %v", order, want)
	}
	if want := map[int]int{2: 20, 7: 70, 9: 90}; !reflect.DeepEqual(times, want) {
		t.Errorf("got times %v, want %v", times, want)
	}
	overlapping := map[*actor]movement{first: {samples(1, 2, 3), []int{20, 60}}, second: {samples(2, 4, 5), []int{40, 70}}}
	if _, times := addCarries(nil, []carry{{2, 3, first}, {4, 5, second}}, overlapping, clock); !reflect.DeepEqual(times, map[int]int{2: 20, 3: 60, 4: 60, 5: 70}) {
		t.Errorf("got times %v of overlapping carries", times)
	}
	if !reflect.DeepEqual(ball, samples(0, 0, 1, 4, 10)) {
		t.Error("the samples of the replay changed")
	}
}

func TestBuildBoostRounding(t *testing.T) {
	player := &actor{}
	players := newRoster(&Timeline{})
	players.add(player, nil)
	// A millisecond of boosting is less than the amounts show.
	got := buildBoost([]boostChange{
		{frame: 0, player: player, amount: 100, active: true},
		{frame: 1, player: player, amount: 100, active: true, refill: true},
	}, players, &frameClock{times: []float64{0, 0.001}})
	if want := []Boost{{0, 0, 100, true}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestBuildBoostReplays(t *testing.T) {
	timelines := make(map[string]*Timeline)
	for _, name := range []string{"boxcars/ClearedHonorDuel", "boxcars/d52eb", "second", "third"} {
		replay, err := parsers.ParseFile("../samples/"+name+".replay", parsers.ParseOptions{DecodeNetwork: true})
		if err != nil {
			t.Fatal(err)
		}
		if timelines[name], err = Build(replay); err != nil {
			t.Fatal(err)
		}
		checkTimeline(t, replay, timelines[name])
	}
	for _, tt := range []struct {
		replay           string
		player, from, to int
		want             []Boost
	}{
		{"second", 3, 209582, 212049, []Boost{ // The recording ends during the boost.
			{209582, 3, 96.9, true}, {212049, 3, 14.7, true},
		}},
		{"third", 7, 135309, 135344, []Boost{ // The boost starts a frame before the new amount arrives.
			{135309, 7, 15.3, true}, {135344, 7, 14.1, true}, {135344, 7, 26.3, true},
		}},
		{"boxcars/d52eb", 0, 365131, 365195, []Boost{ // The new amount arrives three frames after the pickup.
			{365195, 0, 21.6, true}, {365195, 0, 35.7, true},
		}},
		{"boxcars/ClearedHonorDuel", 0, 236922, 238603, []Boost{{236922, 0, 58.8, true}, {238603, 0, 2.8, true}, {238603, 0, 100, true}}},
		{"boxcars/ClearedHonorDuel", 2, 93266, 93720, []Boost{ // Refilled to the last sent amount.
			{93266, 2, 100, true}, {93583, 2, 89.4, true}, {93583, 2, 100, true}, {93720, 2, 96.5, false},
		}},
	} {
		var got []Boost
		for _, boost := range timelines[tt.replay].Boost {
			if boost.Player == tt.player && boost.Time >= tt.from && boost.Time <= tt.to {
				got = append(got, boost)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("got %+v, want %+v", got, tt.want)
		}
	}
}

func TestCountDown(t *testing.T) {
	s := newScan(&rocket.Replay{})
	for _, timer := range []struct {
		frame int
		value int32
	}{{1, 3}, {2, 3}, {3, 0}, {4, 3}} { // The second one is repeated at a keyframe.
		s.update(timer.frame, 1, &actor{}, "TAGame.GameEvent_TA:ReplicatedGameStateTimeRemaining", timer.value)
	}
	got := countDown(s.timer, &frameClock{times: []float64{0, 1, 2.5, 4, 10, 11.5}})
	want := []Countdown{{1000, 3}, {2000, 2}, {3000, 1}, {4000, 0}, {10000, 3}, {11000, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestScanDemolish(t *testing.T) {
	const attribute = "TAGame.Car_TA:ReplicatedDemolish"
	link := func(id int32) rocket.ActiveActor { return rocket.ActiveActor{Active: true, ActorID: id} }
	none, zero := rocket.ActiveActor{ActorID: -1}, rocket.ActiveActor{}
	const attacker, victim = 0, 1
	for _, tt := range []struct {
		name         string
		car          int32
		attribute    string
		value        interface{}
		hidden, demo bool
	}{
		{"demolition", victim, attribute, rocket.Demolition{Attacker: link(attacker), Victim: link(victim)}, true, true},
		{"extended", victim, attribute + "Extended",
			rocket.DemolitionExtended{Attacker: link(attacker), Victim: link(victim)}, true, true},
		{"custom effect", victim, attribute + "_CustomFX",
			rocket.DemolitionFX{Demolition: rocket.Demolition{Attacker: link(attacker), Victim: link(victim)}}, true, true},
		{"unset attacker", victim, attribute, rocket.Demolition{Attacker: zero, Victim: link(victim)}, true, false},
		{"own demolition", victim, attribute + "Extended",
			rocket.DemolitionExtended{SelfDemolish: true, Attacker: none, Victim: none}, true, false},
		{"goal explosion", victim, attribute + "GoalExplosion",
			rocket.Demolition{Attacker: link(attacker), Victim: link(victim)}, true, false},
		{"goal explosion owner", victim, attribute + "Extended",
			rocket.DemolitionExtended{GoalExplosionOwner: link(5), Attacker: link(attacker), Victim: link(victim)}, true, false},
		{"cleared", attacker, attribute, rocket.Demolition{Attacker: none, Victim: zero}, false, false},
		{"unknown type", attacker, attribute + "Future", []int{1}, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newScan(&rocket.Replay{})
			for _, id := range []int32{attacker, victim} {
				car := &actor{spawn: &rocket.SpawnedActor{Kind: rocket.TrajectoryKindCar}, player: noActor, end: 10}
				s.live[id], s.drivers[car] = car, &actor{isPlayer: true}
			}
			car := s.live[tt.car]
			s.update(3, tt.car, car, tt.attribute, tt.value)
			s.update(4, tt.car, car, tt.attribute, tt.value) // Repeated at a keyframe.
			if car.hidden != tt.hidden || tt.hidden && car.end != 3 {
				t.Errorf("got hidden %v at %d, want %v", car.hidden, car.end, tt.hidden)
			}
			if got := len(s.demos); got != map[bool]int{true: 1}[tt.demo] {
				t.Errorf("got %d demos, want one: %v", got, tt.demo)
			}
		})
	}
}

// Some replays send each demolition twice, with and without its effect, and
// repeat both at keyframes.
func TestScanDemolishWithAndWithoutEffect(t *testing.T) {
	const attribute = "TAGame.Car_TA:ReplicatedDemolish"
	first := rocket.Demolition{
		Attacker: rocket.ActiveActor{Active: true, ActorID: 0}, Victim: rocket.ActiveActor{Active: true, ActorID: 1},
		AttackerVelocity: rocket.Vector3f{X: 2200},
	}
	second := first
	second.AttackerVelocity.X = 2300

	s := newScan(&rocket.Replay{})
	for id := int32(0); id < 2; id++ {
		car := &actor{spawn: &rocket.SpawnedActor{Kind: rocket.TrajectoryKindCar}, player: noActor, end: 10}
		s.live[id], s.drivers[car] = car, &actor{isPlayer: true}
	}
	car := s.live[1]
	for _, step := range []struct {
		frame int
		value rocket.Demolition
	}{{3, first}, {4, first}, {5, second}, {6, second}} {
		s.update(step.frame, 1, car, attribute+"_CustomFX", rocket.DemolitionFX{Demolition: step.value})
		s.update(step.frame, 1, car, attribute, step.value)
	}
	var frames []int
	for _, demo := range s.demos {
		frames = append(frames, demo.frame)
	}
	if want := []int{3, 5}; !reflect.DeepEqual(frames, want) {
		t.Errorf("got demos at frames %v, want %v", frames, want)
	}
}

// The attacker's car and player can arrive after the demolition, which some
// replays send twice, and someone else can take over the car later.
func TestBuildDemolitionPlayers(t *testing.T) {
	objects := []string{
		"Archetypes.Car.Car_Default", "TAGame.Default__PRI_TA", "Engine.Pawn:PlayerReplicationInfo",
		"Engine.PlayerReplicationInfo:PlayerName", "TAGame.RBActor_TA:ReplicatedRBState",
		"TAGame.Car_TA:ReplicatedDemolish", "TAGame.Car_TA:ReplicatedDemolish_CustomFX",
	}
	type actors = []rocket.ActorReplication
	const link, name, state, plain, effect = 2, 3, 4, 5, 6
	const car1, car2, car3, ann, bob, cat = 1, 2, 3, 11, 12, 13
	to := func(id int32) rocket.ActiveActor { return rocket.ActiveActor{Active: true, ActorID: id} }
	update := func(id, object int32, value interface{}) rocket.ActorReplication {
		return rocket.ActorReplication{ActorID: id, Attributes: []rocket.AttributeUpdate{{ObjectIndex: object, Value: value}}}
	}
	car := func(id int32) actors {
		return actors{
			{ActorID: id, Spawn: &rocket.SpawnedActor{ObjectIndex: 0, Kind: rocket.TrajectoryKindCar}},
			update(id, state, rocket.RigidBodyState{Rotation: rocket.Quaternion{W: 1}}),
		}
	}
	join := func(groups ...actors) (all actors) {
		for _, group := range groups {
			all = append(all, group...)
		}
		return all
	}
	var players actors
	for id, text := range map[int32]string{ann: "ann", bob: "bob", cat: "cat"} {
		players = append(players, rocket.ActorReplication{ActorID: id, Spawn: &rocket.SpawnedActor{ObjectIndex: 1}}, update(id, name, text))
	}
	const dan = 14
	unnamed := actors{{ActorID: dan, Spawn: &rocket.SpawnedActor{ObjectIndex: 1}}, update(car1, link, to(dan))}
	victim := join(players, car(car2), actors{update(car2, link, to(bob))})
	demo := rocket.Demolition{Attacker: to(car1), Victim: to(car2)}
	first := actors{update(car2, effect, rocket.DemolitionFX{Demolition: demo})}
	second := actors{update(car2, plain, demo)}
	linked := actors{update(car1, link, to(ann))}
	deleted, handedOver := actors{{ActorID: car1, Deleted: true}}, actors{update(car1, link, to(cat))}
	otherCar := join(car(car3), actors{update(car3, link, to(ann))}) // Lists ann as a player.

	for _, tt := range []struct {
		name   string
		frames []actors
		want   []string
		open   int // Demolitions that still wait for a player at the end.
	}{
		{"player known", []actors{join(victim, car(car1), linked), join(first, second)}, []string{"100 ann bob"}, 0},
		{"player known later", []actors{join(victim, car(car1)), first, join(linked, second)}, []string{"100 ann bob"}, 0},
		{"player never known", []actors{join(victim, car(car1)), first, second}, nil, 1},
		{"car removed before its player is known", []actors{join(victim, car(car1)), first, deleted, second}, nil, 0},
		{"car spawns later in the frame", []actors{victim, join(first, car(car1), linked, second)}, []string{"100 ann bob"}, 0},
		{"car never spawns", []actors{victim, first, join(car(car1), linked, second)}, nil, 0},
		{"car spawns and disappears in the frame", []actors{
			victim, join(first, car(car1), linked, second, deleted), otherCar,
		}, []string{"100 ann bob"}, 0},
		{"ID reused in the frame", []actors{
			victim, join(first, car(car1), linked, second, deleted, car(car1), handedOver), otherCar,
		}, []string{"100 ann bob"}, 0},
		{"new driver later", []actors{
			join(victim, car(car1), linked), join(first, second), handedOver, otherCar,
		}, []string{"100 ann bob"}, 0},
		{"new driver named after it", []actors{
			join(victim, car(car1), linked), join(unnamed, first, actors{update(dan, name, "dan")}, second),
		}, []string{"100 dan bob"}, 0},
		{"driver named after leaving the car", []actors{
			join(victim, car(car1), unnamed), join(first, second), handedOver,
			join(actors{update(dan, name, "dan")}, car(car3), actors{update(car3, link, to(dan))}),
		}, []string{"100 dan bob"}, 0},
		{"driver spawns after leaving the car", []actors{
			join(victim, car(car1)),
			join(unnamed[1:], first, second, handedOver, unnamed[:1], actors{update(dan, name, "dan")}),
			join(car(car3), actors{update(car3, link, to(dan))}),
		}, []string{"100 dan bob"}, 0},
		{"new driver leaves before it", []actors{
			join(victim, car(car1), linked), join(unnamed, actors{{ActorID: dan, Deleted: true}}, first, second), otherCar,
		}, []string{"100 ann bob"}, 0},
		{"player and new driver in one frame", []actors{
			join(victim, car(car1)), join(first, linked, second, handedOver), otherCar,
		}, []string{"100 ann bob"}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			replay := &rocket.Replay{Objects: objects}
			for i, frame := range tt.frames {
				replay.Frames = append(replay.Frames, rocket.NetworkFrame{Time: 1 + 0.1*float32(i), Delta: 0.1, Actors: frame})
			}
			timeline, err := Build(replay)
			if err != nil {
				t.Fatal(err)
			}
			var demos []string
			for _, demo := range timeline.Demos {
				demos = append(demos, fmt.Sprint(demo.Time, " ", timeline.Players[demo.Attacker].Name, " ", timeline.Players[demo.Victim].Name))
			}
			if !reflect.DeepEqual(demos, tt.want) {
				t.Errorf("got demos %q, want %q", demos, tt.want)
			}
			if got := len(scanFrames(replay).openDemos); got != tt.open {
				t.Errorf("got %d demolitions that wait for a player, want %d", got, tt.open)
			}
		})
	}
}

func TestBuildRejectsReplaysWithoutMovement(t *testing.T) {
	replay, err := parsers.ParseFile("../samples/first.replay", parsers.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(replay); !errors.Is(err, rocket.ErrNetworkNotDecoded) {
		t.Errorf("undecoded replay: got %v", err)
	}
	replay, err = parsers.ParseFile("../samples/boxcars/no-frames.replay", parsers.ParseOptions{DecodeNetwork: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(replay); !errors.Is(err, ErrNoMovement) {
		t.Errorf("replay without frames: got %v", err)
	}
}
