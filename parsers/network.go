package parsers

import (
	"errors"
	"fmt"
	"math"

	"github.com/sbauer/go-rocket"
)

// NetworkErrorMode controls how network frame decoding handles errors.
type NetworkErrorMode uint8

const (
	// NetworkErrorStrict aborts decoding on the first network error and discards
	// partial frames.
	NetworkErrorStrict NetworkErrorMode = iota
	// NetworkErrorBestEffort stops decoding at the first network error and
	// returns any complete frames decoded before the failing frame alongside
	// the error.
	NetworkErrorBestEffort
)

// NetworkDecodeOptions configures standalone network frame decoding.
type NetworkDecodeOptions struct {
	ErrorMode NetworkErrorMode
}

// NetworkDecodeError reports a failure while decoding a replay's network stream.
type NetworkDecodeError struct {
	// Frame is the 0-based frame index where decoding failed, or -1 if the
	// failure is not tied to a specific frame.
	Frame int
	// DecodedFrames is the number of complete frames returned alongside this
	// error (always 0 in strict mode).
	DecodedFrames int
	// Err is the underlying cause.
	Err error
}

func (e *NetworkDecodeError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Frame >= 0 {
		return fmt.Sprintf("frame %d: %v", e.Frame, e.Err)
	}
	if e.Err == nil {
		return "network decode error"
	}
	return e.Err.Error()
}

func (e *NetworkDecodeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type networkDecoder struct {
	reader      *bitReader
	replay      *rocket.Replay
	lookup      *attributeLookup
	actors      map[int32]*classAttributes
	maxChannels uint64
}

// DecodeNetwork decodes network frames from an already-parsed replay using
// strict error handling. It does not modify replay; assign the returned slice
// to replay.Frames to use Replay.Trajectories or timeline.Build.
func DecodeNetwork(replay *rocket.Replay) ([]rocket.NetworkFrame, error) {
	return DecodeNetworkWithOptions(replay, NetworkDecodeOptions{})
}

// DecodeNetworkWithOptions decodes network frames from an already-parsed replay
// using the supplied options. It does not modify replay; assign the returned
// slice to replay.Frames to use Replay.Trajectories or timeline.Build.
func DecodeNetworkWithOptions(replay *rocket.Replay, options NetworkDecodeOptions) ([]rocket.NetworkFrame, error) {
	if options.ErrorMode > NetworkErrorBestEffort {
		return nil, fmt.Errorf("invalid network error mode: %d", options.ErrorMode)
	}
	if replay == nil {
		return nil, errors.New("replay is nil")
	}
	return decodeNetworkWithOptions(replay, options)
}

func decodeNetwork(replay *rocket.Replay) ([]rocket.NetworkFrame, error) {
	return DecodeNetwork(replay)
}

func decodeNetworkWithOptions(replay *rocket.Replay, options NetworkDecodeOptions) ([]rocket.NetworkFrame, error) {
	failSetup := func(err error) ([]rocket.NetworkFrame, error) {
		return nil, &NetworkDecodeError{Frame: -1, Err: err}
	}
	if replay.HeaderInfo == nil {
		return failSetup(fmt.Errorf("missing replay header"))
	}
	if _, hasNumFrames := replay.Properties["NumFrames"]; !hasNumFrames && len(replay.NetworkData) == 0 {
		return []rocket.NetworkFrame{}, nil
	}
	numFrames, err := networkIntProperty(replay, "NumFrames", -1)
	if err != nil {
		return failSetup(err)
	}
	if numFrames < 0 {
		return failSetup(fmt.Errorf("missing or negative NumFrames"))
	}
	maxChannels, err := networkIntProperty(replay, "MaxChannels", 1023)
	if err != nil {
		return failSetup(err)
	}
	if maxChannels <= 0 {
		return failSetup(fmt.Errorf("invalid MaxChannels %d", maxChannels))
	}
	var lengthErr error
	if uint64(numFrames) > maxNetworkFrames(len(replay.NetworkData)) {
		lengthErr = fmt.Errorf("NumFrames %d exceeds network data length", numFrames)
		if options.ErrorMode == NetworkErrorStrict {
			return failSetup(lengthErr)
		}
	}
	if numFrames == 0 {
		return []rocket.NetworkFrame{}, nil
	}
	lookup, err := newAttributeLookup(replay)
	if err != nil {
		return failSetup(fmt.Errorf("attribute lookup: %w", err))
	}
	decoder := &networkDecoder{
		reader:      newBitReader(replay.NetworkData),
		replay:      replay,
		lookup:      lookup,
		actors:      make(map[int32]*classAttributes),
		maxChannels: uint64(maxChannels),
	}
	frames := make([]rocket.NetworkFrame, 0, initialFrameCapacity(numFrames, len(replay.NetworkData)))
	for index := int32(0); index < numFrames; index++ {
		frame, done, err := decoder.readFrame()
		if err != nil {
			if options.ErrorMode == NetworkErrorBestEffort {
				return frames, &NetworkDecodeError{
					Frame:         int(index),
					DecodedFrames: len(frames),
					Err:           err,
				}
			}
			return nil, &NetworkDecodeError{
				Frame: int(index),
				Err:   err,
			}
		}
		if done {
			break
		}
		frames = append(frames, frame)
	}
	if lengthErr != nil {
		return frames, &NetworkDecodeError{
			Frame:         -1,
			DecodedFrames: len(frames),
			Err:           lengthErr,
		}
	}
	return frames, nil
}

const maxInitialFrameCapacity = 65536

func maxNetworkFrames(dataLen int) uint64 {
	if dataLen <= 0 {
		return 0
	}
	return uint64(dataLen) * 8 / 65
}

func initialFrameCapacity(numFrames int32, dataLen int) int {
	if numFrames <= 0 {
		return 0
	}
	capU64 := uint64(numFrames)
	if maxFrames := maxNetworkFrames(dataLen); capU64 > maxFrames {
		capU64 = maxFrames
	}
	if capU64 > maxInitialFrameCapacity {
		capU64 = maxInitialFrameCapacity
	}
	return int(capU64)
}

func networkIntProperty(replay *rocket.Replay, name string, fallback int32) (int32, error) {
	property, ok := replay.Properties[name]
	if !ok {
		return fallback, nil
	}
	if property == nil {
		return 0, fmt.Errorf("%s property is nil", name)
	}
	value, ok := property.Value.(int32)
	if !ok {
		return 0, fmt.Errorf("%s property is not an integer", name)
	}
	return value, nil
}

func (decoder *networkDecoder) readFrame() (rocket.NetworkFrame, bool, error) {
	time, err := decoder.reader.readFloat32()
	if err != nil {
		return rocket.NetworkFrame{}, false, fmt.Errorf("time: %w", err)
	}
	delta, err := decoder.reader.readFloat32()
	if err != nil {
		return rocket.NetworkFrame{}, false, fmt.Errorf("delta: %w", err)
	}
	if math.IsNaN(float64(time)) || math.IsInf(float64(time), 0) || time < 0 {
		return rocket.NetworkFrame{}, false, fmt.Errorf("invalid time %v", time)
	}
	if math.IsNaN(float64(delta)) || math.IsInf(float64(delta), 0) || delta < 0 {
		return rocket.NetworkFrame{}, false, fmt.Errorf("invalid delta %v", delta)
	}
	if time == 0 && delta == 0 {
		if decoder.remainingIsTrailingPadding() {
			return rocket.NetworkFrame{}, true, nil
		}
		return rocket.NetworkFrame{}, false, fmt.Errorf("end of network data before expected frame count")
	}

	frame := rocket.NetworkFrame{Time: time, Delta: delta}
	for {
		present, err := decoder.reader.readBit()
		if err != nil {
			return rocket.NetworkFrame{}, false, fmt.Errorf("actor presence: %w", err)
		}
		if !present {
			return frame, false, nil
		}
		replication, err := decoder.readActor()
		if err != nil {
			return rocket.NetworkFrame{}, false, err
		}
		frame.Actors = append(frame.Actors, replication)
	}
}

func (decoder *networkDecoder) remainingIsTrailingPadding() bool {
	if decoder.reader.remainingBitsAreZero(0, 0) {
		return true
	}
	if !decoder.versionAtLeast(868, 24, 10) {
		return false
	}
	if decoder.reader.remainingBits() <= 39 && decoder.reader.remainingBitsAreZero(32, 0) {
		return true
	}
	return decoder.reader.remainingBitsAreZero(0, 32)
}

func (decoder *networkDecoder) readActor() (rocket.ActorReplication, error) {
	id, err := decoder.reader.readBoundedUint(decoder.maxChannels)
	if err != nil {
		return rocket.ActorReplication{}, fmt.Errorf("actor ID: %w", err)
	}
	actorID := int32(id)
	alive, err := decoder.reader.readBit()
	if err != nil {
		return rocket.ActorReplication{}, fmt.Errorf("actor %d alive: %w", actorID, err)
	}
	replication := rocket.ActorReplication{ActorID: actorID}
	if !alive {
		delete(decoder.actors, actorID)
		replication.Deleted = true
		return replication, nil
	}
	isNew, err := decoder.reader.readBit()
	if err != nil {
		return rocket.ActorReplication{}, fmt.Errorf("actor %d new: %w", actorID, err)
	}
	if isNew {
		spawn, attributes, err := decoder.readSpawn()
		if err != nil {
			return rocket.ActorReplication{}, fmt.Errorf("actor %d spawn: %w", actorID, err)
		}
		decoder.actors[actorID] = attributes
		replication.Spawn = spawn
		return replication, nil
	}
	attributes, ok := decoder.actors[actorID]
	if !ok {
		return rocket.ActorReplication{}, fmt.Errorf("actor %d updated before spawn", actorID)
	}
	for {
		present, err := decoder.reader.readBit()
		if err != nil {
			return rocket.ActorReplication{}, fmt.Errorf("actor %d attribute presence: %w", actorID, err)
		}
		if !present {
			return replication, nil
		}
		if attributes.maxStreamID < 0 {
			return rocket.ActorReplication{}, fmt.Errorf("actor %d has no attributes", actorID)
		}
		stream, err := decoder.reader.readBoundedUint(uint64(attributes.maxStreamID) + 1)
		if err != nil {
			return rocket.ActorReplication{}, fmt.Errorf("actor %d stream ID: %w", actorID, err)
		}
		objectIndex, ok := attributes.streams[int32(stream)]
		if !ok {
			return rocket.ActorReplication{}, fmt.Errorf("actor %d has unknown stream ID %d", actorID, stream)
		}
		name := decoder.replay.Objects[objectIndex]
		value, err := decoder.readAttribute(name)
		if err != nil {
			return rocket.ActorReplication{}, fmt.Errorf("actor %d attribute %q: %w", actorID, name, err)
		}
		replication.Attributes = append(replication.Attributes, rocket.AttributeUpdate{
			StreamID:    int32(stream),
			ObjectIndex: objectIndex,
			Value:       value,
		})
	}
}

func (decoder *networkDecoder) readSpawn() (*rocket.SpawnedActor, *classAttributes, error) {
	spawn := &rocket.SpawnedActor{}
	header := decoder.replay.HeaderInfo
	isLAN := false
	if property := decoder.replay.Properties["MatchType"]; property != nil {
		isLAN = property.Value == "Lan"
	}
	hasName := header.EngineVersion > 868 ||
		(header.EngineVersion == 868 && (header.LicenseeVersion >= 20 ||
			(header.LicenseeVersion >= 14 && !isLAN)))
	if hasName {
		name, err := decoder.reader.readInt(32)
		if err != nil {
			return nil, nil, fmt.Errorf("name index: %w", err)
		}
		nameIndex := int32(name)
		spawn.NameIndex = &nameIndex
	}
	if _, err := decoder.reader.readBit(); err != nil {
		return nil, nil, fmt.Errorf("spawn flag: %w", err)
	}
	object, err := decoder.reader.readInt(32)
	if err != nil {
		return nil, nil, fmt.Errorf("object index: %w", err)
	}
	spawn.ObjectIndex = int32(object)
	attributes, err := decoder.lookup.forObject(spawn.ObjectIndex)
	if err != nil {
		return nil, nil, err
	}
	spawn.Kind = trajectoryKindForAttributes(attributes)
	location, rotation, err := spawnTrajectoryForAttributes(attributes)
	if err != nil {
		return nil, nil, err
	}
	if location {
		vector, err := decoder.reader.readVector3i(header.NetVersion)
		if err != nil {
			return nil, nil, fmt.Errorf("location: %w", err)
		}
		spawn.Location = &rocket.Vector3i{X: vector.X, Y: vector.Y, Z: vector.Z}
	}
	if rotation {
		value, err := decoder.reader.readRotation()
		if err != nil {
			return nil, nil, fmt.Errorf("rotation: %w", err)
		}
		spawn.Rotation = &rocket.Rotation{Yaw: value.Yaw, Pitch: value.Pitch, Roll: value.Roll}
	}
	return spawn, attributes, nil
}

func spawnTrajectoryForAttributes(attributes *classAttributes) (location, rotation bool, err error) {
	if attributes == nil {
		return false, false, fmt.Errorf("missing class attributes")
	}
	for current := attributes; current != nil; current = current.parent {
		if loc, rot, ok := knownSpawnTrajectory(current.className); ok {
			return loc, rot, nil
		}
	}
	return false, false, sentinelError{
		sentinel: rocket.ErrUnknownClass,
		msg:      fmt.Sprintf("unknown spawn trajectory for class %q", attributes.className),
	}
}

func spawnTrajectory(class string) (location, rotation bool, err error) {
	if loc, rot, ok := knownSpawnTrajectory(class); ok {
		return loc, rot, nil
	}
	return false, false, sentinelError{
		sentinel: rocket.ErrUnknownClass,
		msg:      fmt.Sprintf("unknown spawn trajectory for class %q", class),
	}
}

func knownSpawnTrajectory(class string) (location, rotation, ok bool) {
	for class != "" {
		switch class {
		case "Engine.ZoneInfo", "TAGame.BreakOutActor_Platform_TA",
			"TAGame.CrowdActor_TA", "TAGame.CrowdManager_TA",
			"TAGame.HauntedBallTrapTrigger_TA", "TAGame.InMapScoreboard_TA",
			"TAGame.PlayerStart_Platform_TA", "TAGame.VehiclePickup_Boost_TA",
			"TAGame.VoteActor_TA":
			return false, false, true
		case "TAGame.RBActor_TA", "TAGame.KeepUpIndicator_TA":
			return true, true, true
		case "Engine.Actor":
			return true, false, true
		}
		parent, known := knownClassParents[class]
		if !known {
			return false, false, false
		}
		class = parent
	}
	return false, false, false
}

// trajectoryKindForAttributes identifies cars and balls by class ancestry,
// falling back to the replay's resolved NetCache parent chain.
func trajectoryKindForAttributes(attributes *classAttributes) rocket.TrajectoryKind {
	for current := attributes; current != nil; current = current.parent {
		if kind := trajectoryKind(current.className); kind != "" {
			return kind
		}
	}
	return ""
}

// trajectoryKind identifies cars and balls by their class ancestry.
func trajectoryKind(class string) rocket.TrajectoryKind {
	for class != "" {
		switch class {
		case "TAGame.Car_TA":
			return rocket.TrajectoryKindCar
		case "TAGame.Ball_TA":
			return rocket.TrajectoryKindBall
		}
		class = knownClassParents[class]
	}
	return ""
}
