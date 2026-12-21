package rocket

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrNetworkNotDecoded reports that a replay has network data but was parsed
// without decoding it.
var ErrNetworkNotDecoded = errors.New("replay network data has not been decoded")

// TrajectoryKind identifies the kind of actor tracked by an ActorTrajectory.
type TrajectoryKind string

const (
	TrajectoryKindCar  TrajectoryKind = "car"
	TrajectoryKindBall TrajectoryKind = "ball"
)

// PositionSample records a known actor state at a replay frame.
//
// Rotation is a unit quaternion for every replay version. It is nil when the
// position comes from spawn data. The velocities are nil when the replay does
// not include them, such as for sleeping actors. See RigidBodyState for units.
type PositionSample struct {
	Frame           int
	Time            float32
	Position        Vector3f
	Rotation        *Quaternion
	LinearVelocity  *Vector3f
	AngularVelocity *Vector3f
}

// TrajectoryPlayer identifies the player controlling a car. Trajectories of
// the same player share a TrajectoryPlayer until the player leaves the match.
type TrajectoryPlayer struct {
	ActorID  int32 // Network actor ID of the player's PlayerReplicationInfo.
	Name     string
	UniqueID *UniqueID
}

// ActorTrajectory contains the known states for one actor lifetime.
// Instance distinguishes actor ID reuse; it starts at zero for each actor ID.
type ActorTrajectory struct {
	ActorID    int32
	Instance   int
	Kind       TrajectoryKind
	ObjectName string
	Player     *TrajectoryPlayer // Nil for balls and cars without a known player.
	Team       *int32            // Last known team of the player: 0 for blue, 1 for orange.
	Samples    []PositionSample
}

// liveActor is the state of a network actor that has not been deleted.
type liveActor struct {
	spawn       *SpawnedActor
	trajectory  int               // Index into the trajectories, or -1.
	playerActor *int32            // The player actor linked to a car.
	player      *TrajectoryPlayer // Set for player actors.
	teamActor   *int32            // The team actor linked to a player.
	team        *int32            // The last known team of a player.
}

// Trajectories derives car and ball movement from decoded network frames.
// It records at most one sample per actor and frame, using only positions
// present in rigid-body updates or, when a frame has none, new spawns.
//
// Keyframes repeat the spawns of live actors. Those repeats continue the
// existing trajectory; reusing an actor ID for another actor starts a new one.
//
// It returns ErrNetworkNotDecoded if the replay's network data was not decoded.
func (replay *Replay) Trajectories() ([]ActorTrajectory, error) {
	if replay == nil {
		return nil, fmt.Errorf("replay is nil")
	}
	if replay.Frames == nil && len(replay.NetworkData) > 0 {
		return nil, ErrNetworkNotDecoded
	}

	trajectories := make([]ActorTrajectory, 0)
	live := make(map[int32]*liveActor)
	instances := make(map[int32]int)

	// Links can arrive in any order, so resolve them once a frame is complete and
	// before any of them changes.
	resolveLinks := func() {
		for _, actor := range live {
			if actor.teamActor == nil {
				continue
			}
			if team := live[*actor.teamActor]; team != nil {
				if number, ok := teamNumber(replay.objectName(team.spawn.ObjectIndex)); ok {
					actor.team = &number
				}
			}
		}
		for _, actor := range live {
			if actor.trajectory < 0 || actor.playerActor == nil {
				continue
			}
			if player := live[*actor.playerActor]; player != nil && player.player != nil {
				trajectories[actor.trajectory].setPlayer(player.player, player.team)
			}
		}
	}
	// Removing an actor settles its links first, then drops links to its ID so
	// that they cannot refer to another actor that reuses it.
	remove := func(id int32) {
		if live[id] == nil {
			return
		}
		resolveLinks()
		delete(live, id)
		for _, actor := range live {
			if actor.playerActor != nil && *actor.playerActor == id {
				actor.playerActor = nil
			}
			if actor.teamActor != nil && *actor.teamActor == id {
				actor.teamActor = nil
			}
		}
	}

	for frameIndex, frame := range replay.Frames {
		for _, replication := range frame.Actors {
			id := replication.ActorID
			if spawn := replication.Spawn; spawn != nil {
				if spawn.ObjectIndex < 0 || uint64(spawn.ObjectIndex) >= uint64(len(replay.Objects)) {
					return nil, fmt.Errorf("frame %d actor %d has invalid spawn object index %d",
						frameIndex, id, spawn.ObjectIndex)
				}
				if actor := live[id]; actor == nil || !sameActor(actor.spawn, spawn) {
					remove(id)
					actor = &liveActor{spawn: spawn, trajectory: -1}
					live[id] = actor
					if spawn.Kind != "" {
						actor.trajectory = len(trajectories)
						trajectories = append(trajectories, ActorTrajectory{
							ActorID: id, Instance: instances[id],
							Kind: spawn.Kind, ObjectName: replay.Objects[spawn.ObjectIndex],
						})
						instances[id]++
						if location := spawn.Location; location != nil {
							trajectories[actor.trajectory].addSample(PositionSample{
								Frame: frameIndex, Time: frame.Time,
								Position: Vector3f{
									X: float32(location.X), Y: float32(location.Y), Z: float32(location.Z),
								},
							})
						}
					}
				}
			}

			if actor := live[id]; actor != nil && !replication.Deleted {
				for _, update := range replication.Attributes {
					if body, ok := update.Value.(RigidBodyState); ok && actor.trajectory >= 0 {
						rotation := replay.orientation(body.Rotation)
						trajectories[actor.trajectory].addSample(PositionSample{
							Frame: frameIndex, Time: frame.Time, Position: body.Location,
							Rotation: &rotation, LinearVelocity: body.LinearVelocity,
							AngularVelocity: body.AngularVelocity,
						})
						continue
					}
					actor.link(id, replay.objectName(update.ObjectIndex), update.Value, resolveLinks)
				}
			}
			if replication.Deleted {
				remove(id)
			}
		}

		resolveLinks()
	}
	return trajectories, nil
}

// addSample appends a sample, replacing any earlier one from the same frame.
func (trajectory *ActorTrajectory) addSample(sample PositionSample) {
	if last := len(trajectory.Samples) - 1; last >= 0 && trajectory.Samples[last].Frame == sample.Frame {
		trajectory.Samples[last] = sample
		return
	}
	trajectory.Samples = append(trajectory.Samples, sample)
}

// setPlayer records the player controlling a car and a copy of their team,
// which is nil if it is not known.
func (trajectory *ActorTrajectory) setPlayer(player *TrajectoryPlayer, team *int32) {
	trajectory.Player = player
	if team == nil {
		trajectory.Team = nil
	} else if trajectory.Team == nil || *trajectory.Team != *team {
		number := *team
		trajectory.Team = &number
	}
}

// link records an attribute that connects cars, players, and teams. It calls
// resolveLinks before changing an existing link.
func (actor *liveActor) link(id int32, attribute string, value interface{}, resolveLinks func()) {
	setTarget := func(link **int32, target ActiveActor) {
		if *link != nil && (!target.Active || **link != target.ActorID) {
			resolveLinks()
		}
		*link = nil
		if target.Active {
			*link = &target.ActorID
		}
	}
	switch attribute {
	case "Engine.Pawn:PlayerReplicationInfo":
		if target, ok := value.(ActiveActor); ok {
			setTarget(&actor.playerActor, target)
		}
		return
	case "Engine.PlayerReplicationInfo:PlayerName", "Engine.PlayerReplicationInfo:UniqueId",
		"Engine.PlayerReplicationInfo:Team":
	default:
		return
	}

	if actor.player == nil {
		actor.player = &TrajectoryPlayer{ActorID: id}
	}
	switch value := value.(type) {
	case string:
		actor.player.Name = value
	case UniqueID:
		actor.player.UniqueID = &value
	case ActiveActor:
		setTarget(&actor.teamActor, value)
	}
}

// sameActor reports whether a spawn repeats the spawn of a live actor. Actor
// names are unique within a replay, but older versions do not encode them.
func sameActor(live, spawn *SpawnedActor) bool {
	if live.ObjectIndex != spawn.ObjectIndex || (live.NameIndex == nil) != (spawn.NameIndex == nil) {
		return false
	}
	return live.NameIndex == nil || *live.NameIndex == *spawn.NameIndex
}

func (replay *Replay) objectName(index int32) string {
	if index < 0 || uint64(index) >= uint64(len(replay.Objects)) {
		return ""
	}
	return replay.Objects[index]
}

func teamNumber(objectName string) (int32, bool) {
	const prefix = "Archetypes.Teams.Team"
	if !strings.HasPrefix(objectName, prefix) {
		return 0, false
	}
	number, err := strconv.ParseInt(strings.TrimPrefix(objectName, prefix), 10, 32)
	return int32(number), err == nil
}

// orientation converts a replicated rotation to a unit quaternion. Before
// network version 7, X is negated pitch, Y is yaw, and Z is roll, in half-turns.
func (replay *Replay) orientation(rotation Quaternion) Quaternion {
	if replay.HeaderInfo == nil || replay.HeaderInfo.NetVersion >= 7 {
		return rotation
	}
	sinPitch, cosPitch := math.Sincos(-float64(rotation.X) * math.Pi / 2)
	sinYaw, cosYaw := math.Sincos(float64(rotation.Y) * math.Pi / 2)
	sinRoll, cosRoll := math.Sincos(float64(rotation.Z) * math.Pi / 2)
	return Quaternion{
		X: float32(cosRoll*sinPitch*sinYaw - sinRoll*cosPitch*cosYaw),
		Y: float32(-cosRoll*sinPitch*cosYaw - sinRoll*cosPitch*sinYaw),
		Z: float32(cosRoll*cosPitch*sinYaw - sinRoll*sinPitch*cosYaw),
		W: float32(cosRoll*cosPitch*cosYaw + sinRoll*sinPitch*sinYaw),
	}
}
