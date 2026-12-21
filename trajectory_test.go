package rocket_test

import (
	"testing"

	rocket "github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/parsers"
	"github.com/sbauer/go-rocket/source"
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
						ObjectIndex: 0, Location: &rocket.Vector3i{X: 100, Y: -200, Z: 300},
					}},
					{ActorID: 2, Spawn: &rocket.SpawnedActor{ObjectIndex: 1}},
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
						ObjectIndex: 1, Location: &rocket.Vector3i{X: 1000},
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
		len(car.Samples) != 2 || car.Samples[0].Position != (rocket.Vector3f{X: 100, Y: -200, Z: 300}) ||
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
		secondBall.Samples[0].Position != (rocket.Vector3f{X: 1000}) ||
		secondBall.Samples[1].Position != (rocket.Vector3f{X: 11}) {
		t.Fatalf("unexpected reused ball trajectory: %+v", secondBall)
	}
}

func TestReplayTrajectoriesDeduplicatesSameFrameUpdates(t *testing.T) {
	replay := &rocket.Replay{
		Objects: []string{"Archetypes.Ball.Ball_Default"},
		Frames: []rocket.NetworkFrame{
			{
				Time: 1,
				Actors: []rocket.ActorReplication{
					{ActorID: 1, Spawn: &rocket.SpawnedActor{
						ObjectIndex: 0, Location: &rocket.Vector3i{X: 0, Y: 0, Z: 93},
					}},
					{ActorID: 1, Attributes: []rocket.AttributeUpdate{
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 0, Y: 0, Z: 92.74}}},
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 1, Y: 2, Z: 92.75}}},
					}},
				},
			},
			{
				Time: 2,
				Actors: []rocket.ActorReplication{
					{ActorID: 1, Attributes: []rocket.AttributeUpdate{
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 10, Y: 20, Z: 93}}},
					}},
					{ActorID: 1, Deleted: true},
					{ActorID: 1, Spawn: &rocket.SpawnedActor{
						ObjectIndex: 0, Location: &rocket.Vector3i{X: 0, Y: 0, Z: 93},
					}},
					{ActorID: 1, Attributes: []rocket.AttributeUpdate{
						{Value: rocket.RigidBodyState{Location: rocket.Vector3f{X: 0, Y: 0, Z: 92.74}}},
					}},
				},
			},
		},
	}

	trajectories, err := replay.Trajectories()
	if err != nil {
		t.Fatal(err)
	}
	if len(trajectories) != 2 {
		t.Fatalf("got %d trajectories, want 2: %+v", len(trajectories), trajectories)
	}
	first, second := trajectories[0], trajectories[1]
	if len(first.Samples) != 2 ||
		first.Samples[0] != (rocket.PositionSample{Frame: 0, Time: 1, Position: rocket.Vector3f{X: 1, Y: 2, Z: 92.75}}) ||
		first.Samples[1] != (rocket.PositionSample{Frame: 1, Time: 2, Position: rocket.Vector3f{X: 10, Y: 20, Z: 93}}) {
		t.Fatalf("unexpected first trajectory samples: %+v", first.Samples)
	}
	if second.Instance != 1 || len(second.Samples) != 1 ||
		second.Samples[0] != (rocket.PositionSample{Frame: 1, Time: 2, Position: rocket.Vector3f{X: 0, Y: 0, Z: 92.74}}) {
		t.Fatalf("unexpected reused trajectory samples: %+v", second.Samples)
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

func TestReplayTrajectoriesFromFixture(t *testing.T) {
	for _, tt := range []struct {
		name string
		path string
	}{
		{"net10_first", "samples/first.replay"},
		{"net12_MaxNumJumps", "samples/boxcars/MaxNumJumps.replay"},
		{"net0_07e9", "samples/boxcars/07e9.replay"},
		{"net2_7083", "samples/boxcars/7083.replay"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			replay, err := parsers.ParseWithOptions(source.FromFile(tt.path),
				parsers.ParseOptions{DecodeNetwork: true})
			if err != nil {
				t.Fatal(err)
			}
			trajectories, err := replay.Trajectories()
			if err != nil {
				t.Fatal(err)
			}
			var cars, balls, samples int
			var checkedBall, checkedCar bool
			for _, trajectory := range trajectories {
				samples += len(trajectory.Samples)
				for i := 1; i < len(trajectory.Samples); i++ {
					if trajectory.Samples[i].Frame <= trajectory.Samples[i-1].Frame {
						t.Fatalf("trajectory actor=%d instance=%d has non-increasing frames %d then %d",
							trajectory.ActorID, trajectory.Instance,
							trajectory.Samples[i-1].Frame, trajectory.Samples[i].Frame)
					}
				}
				switch trajectory.Kind {
				case rocket.TrajectoryKindCar:
					cars++
					if !checkedCar && len(trajectory.Samples) > 0 {
						pos := trajectory.Samples[0].Position
						if pos.Y > -1000 && pos.Y < 1000 {
							t.Errorf("car initial position not in field scale: %+v", pos)
						}
						checkedCar = true
					}
				case rocket.TrajectoryKindBall:
					balls++
					if !checkedBall && len(trajectory.Samples) > 0 {
						pos := trajectory.Samples[0].Position
						if pos.Z < 80 || pos.Z > 200 {
							t.Errorf("ball initial height not in field scale: %+v", pos)
						}
						checkedBall = true
					}
				}
			}
			if cars == 0 || balls == 0 || samples == 0 || !checkedBall || !checkedCar {
				t.Fatalf("fixture yielded cars=%d balls=%d samples=%d", cars, balls, samples)
			}
		})
	}
}

func TestNilReplayTrajectories(t *testing.T) {
	if _, err := (*rocket.Replay)(nil).Trajectories(); err == nil {
		t.Fatal("expected nil replay error")
	}
}
