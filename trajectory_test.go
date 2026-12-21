package rocket_test

import (
	"errors"
	"math"
	"reflect"
	"testing"

	rocket "github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/parsers"
)

func TestReplayTrajectories(t *testing.T) {
	replay := &rocket.Replay{
		Objects: []string{
			"Archetypes.Car.Car_Default",
			"Archetypes.Ball.Ball_Default",
			"Archetypes.Teams.Team0",
		},
		Frames: []rocket.NetworkFrame{
			{
				Time: 1,
				Actors: []rocket.ActorReplication{
					{ActorID: 1, Spawn: &rocket.SpawnedActor{
						ObjectIndex: 0, Kind: rocket.TrajectoryKindCar, Location: &rocket.Vector3i{X: 1, Y: -2, Z: 3},
					}},
					{ActorID: 2, Spawn: &rocket.SpawnedActor{ObjectIndex: 1, Kind: rocket.TrajectoryKindBall}},
					{ActorID: 3, Spawn: &rocket.SpawnedActor{ObjectIndex: 2}},
				},
			},
			{
				Time: 2,
				Actors: []rocket.ActorReplication{
					{ActorID: 1, Attributes: []rocket.AttributeUpdate{
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 4, Y: 5, Z: 6}}},
					}},
					{ActorID: 2, Attributes: []rocket.AttributeUpdate{
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 7, Y: 8, Z: 9}}},
					}},
					{ActorID: 2, Deleted: true},
				},
			},
			{
				Time: 3,
				Actors: []rocket.ActorReplication{
					{ActorID: 2, Spawn: &rocket.SpawnedActor{
						ObjectIndex: 1, Kind: rocket.TrajectoryKindBall, Location: &rocket.Vector3i{X: 10},
					}},
				},
			},
			{
				Time: 4,
				Actors: []rocket.ActorReplication{
					{ActorID: 2, Attributes: []rocket.AttributeUpdate{
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 11}}},
					}},
				},
			},
		},
	}

	trajectories, err := replay.Trajectories()
	if err != nil {
		t.Fatal(err)
	}
	if len(trajectories) != 3 {
		t.Fatalf("got %d trajectories, want 3: %+v", len(trajectories), trajectories)
	}
	car := trajectories[0]
	if car.ActorID != 1 || car.Instance != 0 || car.Kind != rocket.TrajectoryKindCar ||
		len(car.Samples) != 2 || car.Samples[0].Position != (rocket.Vector3f{X: 1, Y: -2, Z: 3}) ||
		car.Samples[1].Frame != 1 || car.Samples[1].Time != 2 ||
		car.Samples[1].Position != (rocket.Vector3f{X: 4, Y: 5, Z: 6}) {
		t.Fatalf("unexpected car trajectory: %+v", car)
	}
	firstBall, secondBall := trajectories[1], trajectories[2]
	if firstBall.ActorID != 2 || firstBall.Instance != 0 || firstBall.Kind != rocket.TrajectoryKindBall ||
		len(firstBall.Samples) != 1 || firstBall.Samples[0].Position != (rocket.Vector3f{X: 7, Y: 8, Z: 9}) {
		t.Fatalf("unexpected first ball trajectory: %+v", firstBall)
	}
	if secondBall.ActorID != 2 || secondBall.Instance != 1 || secondBall.Kind != rocket.TrajectoryKindBall ||
		len(secondBall.Samples) != 2 || secondBall.Samples[0].Frame != 2 ||
		secondBall.Samples[0].Position != (rocket.Vector3f{X: 10}) ||
		secondBall.Samples[1].Position != (rocket.Vector3f{X: 11}) {
		t.Fatalf("unexpected reused ball trajectory: %+v", secondBall)
	}
}

func TestReplayTrajectoriesRejectInvalidSpawnObjectIndex(t *testing.T) {
	replay := &rocket.Replay{
		Frames: []rocket.NetworkFrame{{Actors: []rocket.ActorReplication{
			{ActorID: 9, Spawn: &rocket.SpawnedActor{ObjectIndex: 0}},
		}}},
	}
	if _, err := replay.Trajectories(); err == nil {
		t.Fatal("expected invalid object index error")
	}
}

func TestReplayTrajectoriesContinueAcrossKeyframes(t *testing.T) {
	first, second := int32(4), int32(5)
	spawn := func(name *int32, x int32) *rocket.SpawnedActor {
		return &rocket.SpawnedActor{NameIndex: name, Kind: rocket.TrajectoryKindBall, Location: &rocket.Vector3i{X: x}}
	}
	body := func(x float32) []rocket.AttributeUpdate {
		return []rocket.AttributeUpdate{{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: x}}}}
	}
	replay := &rocket.Replay{
		Objects: []string{"Archetypes.Ball.Ball_Default"},
		Frames: []rocket.NetworkFrame{
			// The rigid body replaces the spawn position from the same frame.
			{Time: 1, Actors: []rocket.ActorReplication{{Spawn: spawn(&first, 1)}, {Attributes: body(2)}}},
			// A repeated spawn of a live actor has a stale position.
			{Time: 2, Actors: []rocket.ActorReplication{{Spawn: spawn(&first, 1)}}},
			{Time: 3, Actors: []rocket.ActorReplication{{Attributes: body(3)}}},
			// A different name is a different actor, even without a deletion.
			{Time: 4, Actors: []rocket.ActorReplication{{Spawn: spawn(&second, 9)}}},
		},
	}
	trajectories, err := replay.Trajectories()
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]float32
	for _, trajectory := range trajectories {
		for _, sample := range trajectory.Samples {
			got = append(got, [2]float32{sample.Time, sample.Position.X})
		}
	}
	want := [][2]float32{{1, 2}, {3, 3}, {4, 9}}
	if len(trajectories) != 2 || trajectories[1].Instance != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v in %d trajectories, want %v in 2", got, len(trajectories), want)
	}
}

func TestReplayTrajectoriesLinkPlayers(t *testing.T) {
	const car, player, team = 1, 2, 3
	replay := &rocket.Replay{
		Objects: []string{
			"Archetypes.Car.Car_Default", "TAGame.Default__PRI_TA", "Archetypes.Teams.Team1",
			"Engine.Pawn:PlayerReplicationInfo", "Engine.PlayerReplicationInfo:PlayerName",
			"Engine.PlayerReplicationInfo:UniqueId", "Engine.PlayerReplicationInfo:Team",
		},
		Frames: []rocket.NetworkFrame{
			{Actors: []rocket.ActorReplication{
				{ActorID: car, Spawn: &rocket.SpawnedActor{Kind: rocket.TrajectoryKindCar}},
				{ActorID: car, Attributes: []rocket.AttributeUpdate{
					{ObjectIndex: 3, Value: rocket.ActiveActor{Active: true, ActorID: player}},
				}},
			}},
			// The player and team arrive after the car that refers to them.
			{Actors: []rocket.ActorReplication{
				{ActorID: player, Spawn: &rocket.SpawnedActor{ObjectIndex: 1}},
				{ActorID: player, Attributes: []rocket.AttributeUpdate{
					{ObjectIndex: 4, Value: "driver"},
					{ObjectIndex: 5, Value: rocket.UniqueID{SystemID: 1, RemoteID: uint64(7)}},
					{ObjectIndex: 6, Value: rocket.ActiveActor{Active: true, ActorID: team}},
				}},
				{ActorID: team, Spawn: &rocket.SpawnedActor{ObjectIndex: 2}},
			}},
			// Leaving the match must not erase what was known.
			{Actors: []rocket.ActorReplication{
				{ActorID: car, Attributes: []rocket.AttributeUpdate{{ObjectIndex: 3, Value: rocket.ActiveActor{ActorID: -1}}}},
				{ActorID: player, Attributes: []rocket.AttributeUpdate{{ObjectIndex: 6, Value: rocket.ActiveActor{ActorID: -1}}}},
				{ActorID: player, Deleted: true},
			}},
		},
	}
	trajectories, err := replay.Trajectories()
	if err != nil {
		t.Fatal(err)
	}
	if len(trajectories) != 1 {
		t.Fatalf("got %d trajectories, want 1", len(trajectories))
	}
	want := &rocket.TrajectoryPlayer{
		ActorID: player, Name: "driver", UniqueID: &rocket.UniqueID{SystemID: 1, RemoteID: uint64(7)},
	}
	got := trajectories[0]
	if !reflect.DeepEqual(got.Player, want) || got.Team == nil || *got.Team != 1 {
		t.Fatalf("got player %+v team %v, want %+v on team 1", got.Player, got.Team, want)
	}
}

func TestReplayTrajectoriesLinkLifetimes(t *testing.T) {
	const car, first, second, blue, orange, camera = 1, 2, 3, 4, 5, 6
	replay := func(frames []rocket.NetworkFrame) *rocket.Replay {
		return &rocket.Replay{Frames: frames, Objects: []string{
			"Archetypes.Car.Car_Default", "TAGame.Default__PRI_TA", "Archetypes.Teams.Team0",
			"Archetypes.Teams.Team1", "TAGame.Default__CameraSettingsActor_TA",
			"Engine.Pawn:PlayerReplicationInfo", "Engine.PlayerReplicationInfo:PlayerName",
			"Engine.PlayerReplicationInfo:Team",
		}}
	}
	type actor = rocket.ActorReplication
	type frame = []actor
	spawn := func(id, object int32) actor {
		spawned := &rocket.SpawnedActor{ObjectIndex: object}
		if id == car {
			spawned.Kind = rocket.TrajectoryKindCar
		}
		return actor{ActorID: id, Spawn: spawned}
	}
	remove := func(id int32) actor { return actor{ActorID: id, Deleted: true} }
	update := func(id, attribute int32, value interface{}) actor {
		return actor{ActorID: id, Attributes: []rocket.AttributeUpdate{{ObjectIndex: attribute, Value: value}}}
	}
	drive := func(player int32) actor { return update(car, 5, rocket.ActiveActor{Active: true, ActorID: player}) }
	exit := update(car, 5, rocket.ActiveActor{ActorID: -1})
	name := func(id int32, name string) actor { return update(id, 6, name) }
	join := func(id, team int32) actor { return update(id, 7, rocket.ActiveActor{Active: true, ActorID: team}) }
	leave := func(id int32) actor { return update(id, 7, rocket.ActiveActor{ActorID: -1}) }

	// Every case starts with a car, two teams, and player A on orange.
	setup := frame{
		spawn(camera, 4), spawn(car, 0), spawn(blue, 2), spawn(orange, 3),
		spawn(first, 1), name(first, "A"), join(first, orange),
	}
	for _, tt := range []struct {
		name       string
		frames     []frame
		wantPlayer string
		wantTeam   int32 // -1 for no known team.
	}{
		{"player ID reused after unlink", []frame{
			{drive(first)}, {exit}, {remove(first)}, {spawn(first, 1), name(first, "B"), join(first, blue)},
		}, "A", 1},
		{"player ID reused without unlink", []frame{
			{drive(first)}, {remove(first)}, {spawn(first, 1), name(first, "B"), join(first, blue)},
		}, "A", 1},
		{"player ID reused in one frame", []frame{
			{drive(first), remove(first), spawn(first, 1), name(first, "B"), join(first, blue)},
		}, "A", 1},
		{"car deleted in its link frame", []frame{{drive(first), remove(car)}}, "A", 1},
		{"player deleted in its link frame", []frame{{drive(first), remove(first)}}, "A", 1},
		{"team deleted in its link frame", []frame{{drive(first), remove(orange)}}, "A", 1},
		{"car unlinked in its link frame", []frame{{drive(first), exit, remove(first)}}, "A", 1},
		{"player leaves team in link frame", []frame{{drive(first), leave(first)}}, "A", 1},
		{"player joins and leaves team in one frame", []frame{
			{spawn(second, 1), name(second, "B"), drive(second), join(second, blue), leave(second)},
		}, "B", 0},
		{"car linked after player leaves team", []frame{{leave(first)}, {drive(first)}}, "A", 1},
		{"team deleted before car is linked", []frame{{remove(orange)}, {drive(first)}}, "A", 1},
		{"new driver has another team", []frame{
			{drive(first)}, {spawn(second, 1), name(second, "B"), join(second, blue), drive(second)},
		}, "B", 0},
		{"new driver has no known team", []frame{
			{drive(first)}, {spawn(second, 1), name(second, "B"), drive(second)},
		}, "B", -1},
		{"new driver joins a team later", []frame{
			{drive(first)}, {spawn(second, 1), name(second, "B"), drive(second)}, {join(second, blue)},
		}, "B", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// An unrelated deletion must not change the result, wherever it occurs.
			var events int
			for _, actors := range tt.frames {
				events += len(actors)
			}
			for deletion := -1; deletion < events; deletion++ {
				frames, event := []rocket.NetworkFrame{{Actors: setup}}, 0
				for _, actors := range tt.frames {
					var replications []actor
					for _, replication := range actors {
						replications = append(replications, replication)
						if event == deletion {
							replications = append(replications, remove(camera))
						}
						event++
					}
					frames = append(frames, rocket.NetworkFrame{Actors: replications})
				}
				trajectories, err := replay(frames).Trajectories()
				if err != nil {
					t.Fatal(err)
				}
				player, team := "", int32(-1)
				if trajectories[0].Player != nil {
					player = trajectories[0].Player.Name
				}
				if trajectories[0].Team != nil {
					team = *trajectories[0].Team
				}
				if player != tt.wantPlayer || team != tt.wantTeam {
					t.Errorf("camera deleted after event %d: got player %q on team %d, want %q on team %d",
						deletion, player, team, tt.wantPlayer, tt.wantTeam)
				}
			}
		})
	}
}

func TestReplayTrajectoriesRequireDecodedNetwork(t *testing.T) {
	replay, err := parsers.ParseFile("samples/first.replay", parsers.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replay.Trajectories(); !errors.Is(err, rocket.ErrNetworkNotDecoded) {
		t.Fatalf("got %v, want ErrNetworkNotDecoded", err)
	}
	for _, options := range []parsers.ParseOptions{{}, {DecodeNetwork: true}} {
		replay, err := parsers.ParseFile("samples/boxcars/no-frames.replay", options)
		if err != nil {
			t.Fatal(err)
		}
		if trajectories, err := replay.Trajectories(); err != nil || len(trajectories) != 0 {
			t.Fatalf("replay without network data: got %d trajectories, %v", len(trajectories), err)
		}
	}
}

// The fixtures cover each rigid-body encoding: 07e9 and 7083 have whole-unit
// positions and Euler rotations, and the rest have current ones. Every kickoff
// has a new ball and new cars, and demolished cars respawn as new actors.
func TestReplayTrajectoriesFromFixtures(t *testing.T) {
	for _, tt := range []struct {
		name          string
		cars, balls   int
		width, length float64
		players       map[string]int32
	}{
		{"first", 8, 2, 4096, 6000, map[string]int32{
			"AverageJoeMomma1": 0, "drwfan1926": 0, "Tokyno23": 1, "public.void": 1,
		}},
		{"boxcars/07e9", 1, 1, 2967, 3581, map[string]int32{"Nadir": 1}},
		{"boxcars/7083", 44, 10, 2967, 3581, map[string]int32{
			"Beast": 0, "Leon": 0, "Pringles": 0, "Wolfman": 0, "zedomarG&K": 0, "Nutzlich": 1, "Vestral": 1,
		}},
		{"boxcars/d52eb", 36, 9, 4096, 6000, map[string]int32{
			"Fryzigg": 0, "[ZSU] RyanTheHawaiianSeaLion": 0, "FunFactJac": 1, "Mungo DJ": 1,
		}},
		{"boxcars/MaxNumJumps", 17, 7, 4096, 6000, map[string]int32{"Jester": 0, "rgewfewfd": 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			replay, err := parsers.ParseFile("samples/"+tt.name+".replay", parsers.ParseOptions{DecodeNetwork: true})
			if err != nil {
				t.Fatal(err)
			}
			trajectories, err := replay.Trajectories()
			if err != nil {
				t.Fatal(err)
			}

			var cars, balls, driving, aligned int
			var maxX, maxY, maxSpeed float64
			players := make(map[string]int32)
			for _, trajectory := range trajectories {
				isCar := trajectory.Kind == rocket.TrajectoryKindCar
				if isCar {
					cars++
					if trajectory.Player == nil || trajectory.Player.Name == "" {
						t.Fatalf("car %d instance %d has no player", trajectory.ActorID, trajectory.Instance)
					}
					if trajectory.Team == nil {
						t.Fatalf("car %d instance %d has no team", trajectory.ActorID, trajectory.Instance)
					}
					players[trajectory.Player.Name] = *trajectory.Team
				} else {
					balls++
				}
				for i, sample := range trajectory.Samples {
					if i > 0 && sample.Frame <= trajectory.Samples[i-1].Frame {
						t.Fatalf("actor %d has two samples for frame %d", trajectory.ActorID, sample.Frame)
					}
					maxX = math.Max(maxX, math.Abs(float64(sample.Position.X)))
					maxY = math.Max(maxY, math.Abs(float64(sample.Position.Y)))
					if !isCar || sample.LinearVelocity == nil {
						continue
					}
					q, v := sample.Rotation, sample.LinearVelocity
					speed := length(*v)
					maxSpeed = math.Max(maxSpeed, speed)
					// A car driving fast on the floor is upright and faces its direction of travel.
					if sample.Position.Z < 25 && speed > 1500 && math.Abs(float64(v.Z)) < 50 {
						driving++
						forward := rocket.Vector3f{X: 1 - 2*(q.Y*q.Y+q.Z*q.Z), Y: 2 * (q.X*q.Y + q.W*q.Z), Z: 2 * (q.X*q.Z - q.W*q.Y)}
						up := 1 - 2*(q.X*q.X+q.Y*q.Y)
						if float64(forward.X*v.X+forward.Y*v.Y+forward.Z*v.Z) > 0.9*speed && up > 0.9 {
							aligned++
						}
					}
				}
			}
			if cars != tt.cars || balls != tt.balls {
				t.Errorf("got %d cars and %d balls, want %d and %d", cars, balls, tt.cars, tt.balls)
			}
			if !reflect.DeepEqual(players, tt.players) {
				t.Errorf("got players %v, want %v", players, tt.players)
			}
			if maxX > tt.width || maxY > tt.length || maxY < tt.length*0.9 {
				t.Errorf("positions reach %.0f by %.0f on a %.0f by %.0f field", maxX, maxY, tt.width, tt.length)
			}
			if maxSpeed < 1400 || maxSpeed > 2301 {
				t.Errorf("top car speed is %.0f, want at most the game's limit of 2300", maxSpeed)
			}
			if tt.name != "boxcars/07e9" && driving < 100 || aligned*100 < driving*95 {
				t.Errorf("%d of %d driving samples face their direction of travel", aligned, driving)
			}
		})
	}
}

func TestReplayTrajectoriesConvertLegacyRotation(t *testing.T) {
	for _, tt := range []struct {
		name     string
		rotation rocket.Quaternion
		want     rocket.Quaternion
	}{
		{"yaw", rocket.Quaternion{Y: 0.5}, rocket.Quaternion{Z: math.Sqrt2 / 2, W: math.Sqrt2 / 2}},
		{"pitch up", rocket.Quaternion{X: -0.5}, rocket.Quaternion{Y: -math.Sqrt2 / 2, W: math.Sqrt2 / 2}},
		{"roll", rocket.Quaternion{Z: 0.5}, rocket.Quaternion{X: -math.Sqrt2 / 2, W: math.Sqrt2 / 2}},
	} {
		replay := &rocket.Replay{
			HeaderInfo: &rocket.ReplayHeader{NetVersion: 6},
			Objects:    []string{"Archetypes.Car.Car_Default"},
			Frames: []rocket.NetworkFrame{{Actors: []rocket.ActorReplication{
				{Spawn: &rocket.SpawnedActor{Kind: rocket.TrajectoryKindCar}},
				{Attributes: []rocket.AttributeUpdate{{Value: rocket.RigidBodyState{Rotation: tt.rotation}}}},
			}}},
		}
		trajectories, err := replay.Trajectories()
		if err != nil {
			t.Fatal(err)
		}
		got := trajectories[0].Samples[0].Rotation
		if math.Abs(float64(got.X-tt.want.X))+math.Abs(float64(got.Y-tt.want.Y))+
			math.Abs(float64(got.Z-tt.want.Z))+math.Abs(float64(got.W-tt.want.W)) > 1e-5 {
			t.Errorf("%s: got %+v, want %+v", tt.name, *got, tt.want)
		}
	}
}

func length(v rocket.Vector3f) float64 {
	return math.Sqrt(float64(v.X*v.X + v.Y*v.Y + v.Z*v.Z))
}

func TestNilReplayTrajectories(t *testing.T) {
	if _, err := (*rocket.Replay)(nil).Trajectories(); err == nil {
		t.Fatal("expected nil replay error")
	}
}
