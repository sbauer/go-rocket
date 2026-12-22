package parsers

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/bits"
	"reflect"
	"strings"
	"testing"

	"github.com/sbauer/go-rocket"
	"github.com/sbauer/go-rocket/source"
)

type networkTestWriter struct {
	data []byte
	bits int
}

func (writer *networkTestWriter) write(value uint64, width int) {
	for i := 0; i < width; i++ {
		if writer.bits%8 == 0 {
			writer.data = append(writer.data, 0)
		}
		if value&(uint64(1)<<uint(i)) != 0 {
			writer.data[writer.bits/8] |= 1 << uint(writer.bits%8)
		}
		writer.bits++
	}
}

func (writer *networkTestWriter) bounded(value, max uint64) {
	width := bits.Len64(max) - 1
	low := value & ((uint64(1) << uint(width)) - 1)
	writer.write(low, width)
	high := uint64(1) << uint(width)
	if high < max-low {
		writer.write(value>>uint(width), 1)
	}
}

func (writer *networkTestWriter) frame(time, delta float32) {
	writer.write(uint64(math.Float32bits(time)), 32)
	writer.write(uint64(math.Float32bits(delta)), 32)
}

func (writer *networkTestWriter) actor(id uint64, alive, isNew bool) {
	writer.write(1, 1)
	writer.bounded(id, 8)
	if !alive {
		writer.write(0, 1)
		return
	}
	writer.write(1, 1)
	if isNew {
		writer.write(1, 1)
	} else {
		writer.write(0, 1)
	}
}

func (writer *networkTestWriter) spawn(name, object uint32) {
	writer.write(uint64(name), 32)
	writer.write(0, 1)
	writer.write(uint64(object), 32)
	writer.bounded(0, 22)
	writer.write(3, 2)
	writer.write(0, 2)
	writer.write(2, 2)
}

func networkTestReplay() *rocket.Replay {
	return &rocket.Replay{
		HeaderInfo: &rocket.ReplayHeader{EngineVersion: 868, LicenseeVersion: 28, NetVersion: 10},
		Properties: map[string]*rocket.Property{
			"NumFrames":   {Value: int32(3)},
			"MaxChannels": {Value: int32(8)},
		},
		Objects: []string{"Core.Object", "Engine.Actor", "Engine.Actor:bHidden", "Engine.Actor:DrawScale"},
		ClassIndices: []*rocket.ClassIndex{
			{Class: "Core.Object", Index: 0},
			{Class: "Engine.Actor", Index: 1},
		},
		NetCache: []*rocket.ClassNetCache{
			{ObjectIndex: 0, CacheID: 0, ParentID: 0},
			{ObjectIndex: 1, CacheID: 2, ParentID: 0, Properties: []*rocket.NetCacheProperty{
				{ObjectIndex: 2, StreamID: 0},
				{ObjectIndex: 3, StreamID: 1},
			}},
		},
	}
}

func networkTestData() []byte {
	writer := &networkTestWriter{}
	writer.frame(1, 0.1)
	writer.actor(3, true, true)
	writer.spawn(5, 1)
	writer.write(0, 1)

	writer.frame(1.1, 0.1)
	writer.actor(3, true, false)
	writer.write(1, 1)
	writer.bounded(0, 2)
	writer.write(1, 1)
	writer.write(1, 1)
	writer.bounded(1, 2)
	writer.write(uint64(math.Float32bits(1.5)), 32)
	writer.write(0, 1)
	writer.actor(3, false, false)
	writer.actor(3, true, true)
	writer.spawn(6, 1)
	writer.write(0, 1)

	writer.frame(1.2, 0.1)
	writer.actor(3, true, false)
	writer.write(1, 1)
	writer.bounded(0, 2)
	writer.write(0, 1)
	writer.write(0, 1)
	writer.write(0, 1)
	return writer.data
}

func TestDecodeNetworkActorLifecycle(t *testing.T) {
	replay := networkTestReplay()
	replay.NetworkData = networkTestData()
	frames, err := decodeNetwork(replay)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 || frames[0].Time != 1 || frames[1].Time != 1.1 {
		t.Fatalf("unexpected frames: %+v", frames)
	}
	if len(frames[0].Actors) != 1 || len(frames[1].Actors) != 3 {
		t.Fatalf("unexpected actor counts: %d, %d", len(frames[0].Actors), len(frames[1].Actors))
	}
	first := frames[0].Actors[0]
	if first.ActorID != 3 || first.Spawn == nil || first.Spawn.NameIndex == nil ||
		*first.Spawn.NameIndex != 5 || first.Spawn.ObjectIndex != 1 ||
		!reflect.DeepEqual(first.Spawn.Location, &rocket.Vector3i{X: 1, Y: -2}) ||
		first.Spawn.Rotation != nil {
		t.Fatalf("unexpected spawn: %+v", first)
	}
	updates := frames[1].Actors[0].Attributes
	if len(updates) != 2 || updates[0].ObjectIndex != 2 || updates[0].Value != true ||
		updates[1].ObjectIndex != 3 || updates[1].Value != float32(1.5) {
		t.Fatalf("unexpected updates: %+v", updates)
	}
	if !frames[1].Actors[1].Deleted || frames[1].Actors[2].Spawn == nil ||
		*frames[1].Actors[2].Spawn.NameIndex != 6 {
		t.Fatalf("deletion and reuse were not preserved: %+v", frames[1].Actors)
	}
	if len(frames[2].Actors) != 1 || len(frames[2].Actors[0].Attributes) != 1 ||
		frames[2].Actors[0].Attributes[0].Value != false {
		t.Fatalf("reused actor could not be updated: %+v", frames[2].Actors)
	}
}

func TestDecodeNetworkReplaySpawn(t *testing.T) {
	replay, err := Parse(source.FromFile("../samples/first.replay"))
	if err != nil {
		t.Fatal(err)
	}
	lookup, err := newAttributeLookup(replay)
	if err != nil {
		t.Fatal(err)
	}
	reader := newBitReader(replay.NetworkData)
	if _, err := reader.readFloat32(); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.readFloat32(); err != nil {
		t.Fatal(err)
	}
	present, err := reader.readBit()
	if err != nil || !present {
		t.Fatalf("first actor presence: %v, %v", present, err)
	}
	maxChannels, err := networkIntProperty(replay, "MaxChannels", 1023)
	if err != nil {
		t.Fatal(err)
	}
	decoder := &networkDecoder{
		reader: reader, replay: replay, lookup: lookup,
		actors: make(map[int32]*classAttributes), maxChannels: uint64(maxChannels),
	}
	actor, err := decoder.readActor()
	if err != nil {
		t.Fatal(err)
	}
	if actor.ActorID != 0 || actor.Spawn == nil || actor.Spawn.NameIndex == nil ||
		*actor.Spawn.NameIndex != 0 ||
		replay.Objects[actor.Spawn.ObjectIndex] != "GameInfo_Soccar.GameInfo.GameInfo_Soccar:GameReplicationInfoArchetype" ||
		!reflect.DeepEqual(actor.Spawn.Location, &rocket.Vector3i{}) {
		t.Fatalf("unexpected first replay actor: %+v", actor)
	}
}

func TestDecodeNetworkSpawnVersions(t *testing.T) {
	tests := []struct {
		name      string
		engine    int
		licensee  int
		matchType string
		hasName   bool
	}{
		{"old", 868, 13, "", false},
		{"online", 868, 14, "Online", true},
		{"old LAN", 868, 19, "Lan", false},
		{"new LAN", 868, 20, "Lan", true},
		{"new engine", 869, 0, "Lan", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			replay := networkTestReplay()
			replay.HeaderInfo.EngineVersion = tt.engine
			replay.HeaderInfo.LicenseeVersion = tt.licensee
			replay.Properties["MatchType"] = &rocket.Property{Value: tt.matchType}
			lookup, err := newAttributeLookup(replay)
			if err != nil {
				t.Fatal(err)
			}
			writer := &networkTestWriter{}
			if tt.hasName {
				writer.write(17, 32)
			}
			writer.write(0, 1)
			writer.write(1, 32)
			writer.bounded(0, 22)
			writer.write(2, 2)
			writer.write(2, 2)
			writer.write(2, 2)
			decoder := &networkDecoder{reader: newBitReader(writer.data), replay: replay, lookup: lookup}
			spawn, _, err := decoder.readSpawn()
			if err != nil {
				t.Fatal(err)
			}
			if (spawn.NameIndex != nil) != tt.hasName ||
				(spawn.NameIndex != nil && *spawn.NameIndex != 17) ||
				!reflect.DeepEqual(spawn.Location, &rocket.Vector3i{}) {
				t.Fatalf("unexpected spawn: %+v", spawn)
			}
		})
	}
}

func TestSpawnTrajectoryClasses(t *testing.T) {
	tests := []struct {
		class    string
		location bool
		rotation bool
	}{
		{"TAGame.Car_TA", true, true},
		{"TAGame.Car_KnockOut_TA", true, true},
		{"TAGame.KeepUpIndicator_TA", true, true},
		{"TAGame.GameEvent_Soccar_TA", true, false},
		{"Engine.ZoneInfo", false, false},
		{"TAGame.BreakOutActor_Platform_TA", false, false},
		{"TAGame.CrowdActor_TA", false, false},
		{"TAGame.InMapScoreboard_TA", false, false},
		{"TAGame.PlayerStart_Platform_TA", false, false},
		{"TAGame.VehiclePickup_Boost_TA", false, false},
		{"TAGame.VoteActor_TA", false, false},
	}
	for _, tt := range tests {
		location, rotation, err := spawnTrajectory(tt.class)
		if err != nil || location != tt.location || rotation != tt.rotation {
			t.Fatalf("%s: got %v, %v, %v", tt.class, location, rotation, err)
		}
	}
	if _, _, err := spawnTrajectory("Unknown.Class"); err == nil {
		t.Fatal("expected an error for an unknown class")
	}

	// Custom classes resolved via NetCache parent chain inherit their ancestor's spawn trajectory.
	actorAttrs := &classAttributes{className: "Engine.Actor"}
	customActor := &classAttributes{className: "Game.CustomActor", parent: actorAttrs}
	if loc, rot, err := spawnTrajectoryForAttributes(customActor); err != nil || !loc || rot {
		t.Fatalf("NetCache Engine.Actor fallback: got %v, %v, %v", loc, rot, err)
	}
	rbAttrs := &classAttributes{className: "TAGame.RBActor_TA", parent: actorAttrs}
	customRB := &classAttributes{className: "Game.CustomRB", parent: rbAttrs}
	if loc, rot, err := spawnTrajectoryForAttributes(customRB); err != nil || !loc || !rot {
		t.Fatalf("NetCache RBActor fallback: got %v, %v, %v", loc, rot, err)
	}
	if _, _, err := spawnTrajectoryForAttributes(&classAttributes{className: "Game.Orphan"}); err == nil {
		t.Fatal("expected an error for an unrooted custom class")
	}
}

func TestTrajectoryKindUsesClassAncestry(t *testing.T) {
	for class, want := range map[string]rocket.TrajectoryKind{
		"TAGame.Car_TA":              rocket.TrajectoryKindCar,
		"TAGame.Ball_TA":             rocket.TrajectoryKindBall,
		"TAGame.Ball_Breakout_TA":    rocket.TrajectoryKindBall,
		"TAGame.Ball_Trajectory_TA":  rocket.TrajectoryKindBall,
		"TAGame.CarComponent_TA":     "",
		"TAGame.RBActor_TA":          "",
		"TAGame.Ball_Spawner_TA":     "", // Spawns balls but is not one.
		"TAGame.BallKeepUpComponent": "",
	} {
		if got := trajectoryKind(class); got != want {
			t.Errorf("%s: got %q, want %q", class, got, want)
		}
	}
}

func TestDecodeNetworkErrors(t *testing.T) {
	t.Run("unknown actor", func(t *testing.T) {
		writer := &networkTestWriter{}
		writer.frame(1, 0)
		writer.actor(2, true, false)
		writer.write(0, 1)
		writer.write(0, 1)
		replay := networkTestReplay()
		replay.Properties["NumFrames"].Value = int32(1)
		replay.NetworkData = writer.data
		_, err := decodeNetwork(replay)
		if err == nil || !strings.Contains(err.Error(), "actor 2 updated before spawn") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("truncated actor", func(t *testing.T) {
		writer := &networkTestWriter{}
		writer.frame(1, 0)
		writer.actor(2, true, true)
		replay := networkTestReplay()
		replay.Properties["NumFrames"].Value = int32(1)
		replay.NetworkData = writer.data
		_, err := decodeNetwork(replay)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got %v, want unexpected EOF", err)
		}
	})
	t.Run("unsupported attribute", func(t *testing.T) {
		replay := networkTestReplay()
		replay.NetworkData = networkTestData()
		replay.Objects[2] = "Engine.Actor:Unsupported"
		_, err := decodeNetwork(replay)
		if err == nil || !strings.Contains(err.Error(), `unsupported attribute "Engine.Actor:Unsupported"`) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("missing stream", func(t *testing.T) {
		writer := &networkTestWriter{}
		writer.frame(1, 0)
		writer.actor(3, true, true)
		writer.spawn(1, 1)
		writer.actor(3, true, false)
		writer.write(1, 1)
		writer.bounded(1, 3)
		replay := networkTestReplay()
		replay.Properties["NumFrames"].Value = int32(1)
		replay.NetworkData = writer.data
		replay.NetCache[1].Properties[1].StreamID = 2
		_, err := decodeNetwork(replay)
		if err == nil || !strings.Contains(err.Error(), "unknown stream ID 1") {
			t.Fatalf("got %v", err)
		}
	})
	for _, tt := range []struct {
		name  string
		value interface{}
		want  string
	}{
		{"NumFrames", int32(-1), "NumFrames"},
		{"NumFrames", "2", "not an integer"},
		{"MaxChannels", int32(0), "MaxChannels"},
	} {
		t.Run(tt.name+" "+tt.want, func(t *testing.T) {
			replay := networkTestReplay()
			replay.NetworkData = networkTestData()
			replay.Properties[tt.name].Value = tt.value
			_, err := decodeNetwork(replay)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseNetworkOption(t *testing.T) {
	data := encodeNetworkTestReplay(t, networkTestData())
	metadata, err := Parse(source.FromBytes(data))
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Frames != nil || !bytes.Equal(metadata.NetworkData, networkTestData()) {
		t.Fatal("default parsing should retain raw network data without decoding frames")
	}
	parsed, err := ParseWithOptions(source.FromBytes(data), ParseOptions{DecodeNetwork: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Frames) != 3 || len(parsed.Frames[1].Actors) != 3 {
		t.Fatalf("unexpected decoded frames: %+v", parsed.Frames)
	}
}

func TestDecodeNetworkWithoutFrameCount(t *testing.T) {
	t.Run("empty stream", func(t *testing.T) {
		replay := networkTestReplay()
		delete(replay.Properties, "NumFrames")
		replay.NetworkData = nil
		frames, err := decodeNetwork(replay)
		if err != nil {
			t.Fatal(err)
		}
		if frames == nil || len(frames) != 0 {
			t.Fatalf("got %#v, want an empty frame slice", frames)
		}
	})
	t.Run("non-empty stream", func(t *testing.T) {
		replay := networkTestReplay()
		delete(replay.Properties, "NumFrames")
		replay.NetworkData = networkTestData()
		if _, err := decodeNetwork(replay); err == nil || !strings.Contains(err.Error(), "missing or negative NumFrames") {
			t.Fatalf("got %v, want missing frame count error", err)
		}
	})
}

func TestDecodeNetworkStopsAtTrailingZeroFrame(t *testing.T) {
	t.Run("trailing zero padding", func(t *testing.T) {
		writer := &networkTestWriter{}
		writer.frame(1.0, 0.1)
		writer.write(0, 1)
		writer.frame(0, 0)
		writer.write(0, 1)

		replay := networkTestReplay()
		replay.Properties["NumFrames"].Value = int32(2)
		replay.NetworkData = writer.data

		frames, err := decodeNetwork(replay)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) != 1 || frames[0].Time != 1.0 {
			t.Fatalf("got %+v, want 1 frame", frames)
		}
	})

	t.Run("trailing zero padding with newer trailer", func(t *testing.T) {
		writer := &networkTestWriter{}
		writer.frame(1.0, 0.1)
		writer.write(0, 1)
		writer.frame(0, 0)
		writer.write(0xdeadbeef, 32)

		replay := networkTestReplay()
		replay.Properties["NumFrames"].Value = int32(2)
		replay.NetworkData = writer.data

		frames, err := decodeNetwork(replay)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) != 1 || frames[0].Time != 1.0 {
			t.Fatalf("got %+v, want 1 frame", frames)
		}
	})

	t.Run("non-zero data after zero frame returns error", func(t *testing.T) {
		writer := &networkTestWriter{}
		writer.frame(1.0, 0.1)
		writer.write(0, 1)
		writer.frame(0, 0)
		writer.frame(2.0, 0.1)
		writer.write(0, 1)

		replay := networkTestReplay()
		replay.Properties["NumFrames"].Value = int32(3)
		replay.NetworkData = writer.data

		if _, err := decodeNetwork(replay); err == nil || !strings.Contains(err.Error(), "end of network data before expected frame count") {
			t.Fatalf("got %v, want early end-of-stream error", err)
		}
	})
}

func TestDecodeNetworkStandalone(t *testing.T) {
	t.Run("synthetic replay", func(t *testing.T) {
		data := encodeNetworkTestReplay(t, networkTestData())
		replay, err := Parse(source.FromBytes(data))
		if err != nil {
			t.Fatal(err)
		}
		if replay.Frames != nil {
			t.Fatal("default Parse should leave replay.Frames nil")
		}

		frames, err := DecodeNetwork(replay)
		if err != nil {
			t.Fatal(err)
		}
		if replay.Frames != nil {
			t.Fatal("DecodeNetwork should not mutate replay.Frames")
		}
		if len(frames) != 3 || len(frames[1].Actors) != 3 {
			t.Fatalf("unexpected decoded frames: %+v", frames)
		}

		expected, err := ParseWithOptions(source.FromBytes(data), ParseOptions{DecodeNetwork: true})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(frames, expected.Frames) {
			t.Fatalf("standalone frames differ from ParseWithOptions")
		}
	})

	t.Run("real replay fixture", func(t *testing.T) {
		replay, err := Parse(source.FromFile("../samples/first.replay"))
		if err != nil {
			t.Fatal(err)
		}
		if replay.Frames != nil {
			t.Fatal("default Parse should leave replay.Frames nil")
		}
		if _, err := replay.Trajectories(); !errors.Is(err, rocket.ErrNetworkNotDecoded) {
			t.Fatalf("got %v, want ErrNetworkNotDecoded before decoding", err)
		}

		frames, err := DecodeNetwork(replay)
		if err != nil {
			t.Fatal(err)
		}
		if replay.Frames != nil {
			t.Fatal("DecodeNetwork should not mutate replay.Frames")
		}
		if len(frames) == 0 {
			t.Fatal("expected decoded frames from fixture")
		}

		replay.Frames = frames
		trajectories, err := replay.Trajectories()
		if err != nil {
			t.Fatalf("Trajectories after standalone decode: %v", err)
		}
		if len(trajectories) == 0 {
			t.Fatal("expected trajectories after standalone decode")
		}
	})
}

func TestDecodeNetworkValidation(t *testing.T) {
	t.Run("nil replay", func(t *testing.T) {
		frames, err := DecodeNetwork(nil)
		if frames != nil || err == nil || !strings.Contains(err.Error(), "replay is nil") {
			t.Fatalf("got (%v, %v), want nil replay error", frames, err)
		}
		var netErr *NetworkDecodeError
		if errors.As(err, &netErr) {
			t.Fatalf("nil replay should not return NetworkDecodeError: %T", err)
		}
	})

	t.Run("invalid error mode in DecodeNetworkWithOptions", func(t *testing.T) {
		replay := networkTestReplay()
		replay.NetworkData = networkTestData()
		frames, err := DecodeNetworkWithOptions(replay, NetworkDecodeOptions{ErrorMode: NetworkErrorMode(99)})
		if frames != nil || err == nil || !strings.Contains(err.Error(), "invalid network error mode") {
			t.Fatalf("got (%v, %v), want invalid mode error", frames, err)
		}
		var netErr *NetworkDecodeError
		if errors.As(err, &netErr) {
			t.Fatalf("invalid option should not return NetworkDecodeError: %T", err)
		}
	})

	t.Run("invalid error mode in ParseWithOptions", func(t *testing.T) {
		data := encodeNetworkTestReplay(t, networkTestData())
		replay, err := ParseWithOptions(source.FromBytes(data), ParseOptions{
			DecodeNetwork:    false,
			NetworkErrorMode: NetworkErrorMode(99),
		})
		if replay != nil || err == nil || !strings.Contains(err.Error(), "invalid network error mode") {
			t.Fatalf("got (%v, %v), want invalid mode error", replay, err)
		}
	})

	t.Run("best-effort mode ignored when DecodeNetwork is false", func(t *testing.T) {
		replay := networkTestReplay()
		replay.NetworkData = networkTestData()
		replay.Objects[2] = "Engine.Actor:Unsupported"
		data := encodeReplay(t, replay)

		parsed, err := ParseWithOptions(source.FromBytes(data), ParseOptions{
			DecodeNetwork:    false,
			NetworkErrorMode: NetworkErrorBestEffort,
		})
		if err != nil {
			t.Fatalf("unexpected error when DecodeNetwork is false: %v", err)
		}
		if parsed == nil || parsed.Frames != nil {
			t.Fatalf("expected nil Frames when DecodeNetwork is false, got %+v", parsed)
		}
	})

	t.Run("NetworkDecodeError nil and default formatting", func(t *testing.T) {
		var nilErr *NetworkDecodeError
		if nilErr.Error() != "<nil>" || nilErr.Unwrap() != nil {
			t.Fatalf("unexpected nil receiver behavior: %q, %v", nilErr.Error(), nilErr.Unwrap())
		}
		empty := &NetworkDecodeError{Frame: -1}
		if empty.Error() != "network decode error" {
			t.Fatalf("got %q, want %q", empty.Error(), "network decode error")
		}
	})
}

func unknownClassAtFrameReplay(failFrame int) *rocket.Replay {
	replay := networkTestReplay()
	replay.Objects = append(replay.Objects, "Game.UnknownArchetype")
	unknownIdx := uint32(len(replay.Objects) - 1)

	writer := &networkTestWriter{}
	if failFrame == 0 {
		writer.frame(1.0, 0.1)
		writer.actor(3, true, true)
		writer.spawn(5, unknownIdx)
		writer.write(0, 1)
		replay.Properties["NumFrames"].Value = int32(1)
	} else {
		writer.frame(1.0, 0.1)
		writer.actor(3, true, true)
		writer.spawn(5, 1)
		writer.write(0, 1)

		writer.frame(1.1, 0.1)
		writer.actor(4, true, true)
		writer.spawn(6, unknownIdx)
		writer.write(0, 1)

		writer.frame(1.2, 0.1)
		writer.write(0, 1)
		replay.Properties["NumFrames"].Value = int32(3)
	}
	replay.NetworkData = writer.data
	return replay
}

func truncatedStreamReplay() *rocket.Replay {
	writer := &networkTestWriter{}
	writer.frame(1.0, 0.1)
	writer.actor(3, true, true)
	writer.spawn(5, 1)
	writer.write(0, 1)

	writer.frame(1.1, 0.1)
	writer.write(0, 1)

	// Start frame 2 and truncate mid-actor spawn.
	writer.frame(1.2, 0.1)
	writer.actor(4, true, true)

	replay := networkTestReplay()
	replay.Properties["NumFrames"].Value = int32(10)
	replay.NetworkData = writer.data
	return replay
}

func brokenNetCacheReplay() *rocket.Replay {
	replay := networkTestReplay()
	replay.Objects = append(replay.Objects, "Game.OrphanClass")
	replay.NetCache = append(replay.NetCache, &rocket.ClassNetCache{
		ObjectIndex: int32(len(replay.Objects) - 1),
		CacheID:     99,
		ParentID:    77,
	})
	replay.NetworkData = networkTestData()
	return replay
}

func TestDecodeNetworkWithOptionsErrorModes(t *testing.T) {
	tests := []struct {
		name               string
		buildReplay        func() *rocket.Replay
		wantErrSubstr      string
		wantErrIs          error
		wantStrictFrame    int
		wantBestFrame      int
		wantBestFrames     int
		wantBestNonNilList bool
	}{
		{
			name: "unknown attribute at frame 1",
			buildReplay: func() *rocket.Replay {
				replay := networkTestReplay()
				replay.NetworkData = networkTestData()
				replay.Objects[2] = "Engine.Actor:Unsupported"
				return replay
			},
			wantErrSubstr:      `unsupported attribute "Engine.Actor:Unsupported"`,
			wantStrictFrame:    1,
			wantBestFrame:      1,
			wantBestFrames:     1,
			wantBestNonNilList: true,
		},
		{
			name:               "unknown class at frame 1",
			buildReplay:        func() *rocket.Replay { return unknownClassAtFrameReplay(1) },
			wantErrSubstr:      "has no known class",
			wantStrictFrame:    1,
			wantBestFrame:      1,
			wantBestFrames:     1,
			wantBestNonNilList: true,
		},
		{
			name:               "unknown class at frame 0",
			buildReplay:        func() *rocket.Replay { return unknownClassAtFrameReplay(0) },
			wantErrSubstr:      "has no known class",
			wantStrictFrame:    0,
			wantBestFrame:      0,
			wantBestFrames:     0,
			wantBestNonNilList: true,
		},
		{
			name:               "truncated network stream",
			buildReplay:        truncatedStreamReplay,
			wantErrIs:          io.ErrUnexpectedEOF,
			wantStrictFrame:    -1,
			wantBestFrame:      2,
			wantBestFrames:     2,
			wantBestNonNilList: true,
		},
		{
			name:               "attribute lookup failure",
			buildReplay:        brokenNetCacheReplay,
			wantErrSubstr:      "attribute lookup",
			wantStrictFrame:    -1,
			wantBestFrame:      -1,
			wantBestFrames:     0,
			wantBestNonNilList: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strictReplay := tt.buildReplay()
			strictFrames, strictErr := DecodeNetworkWithOptions(strictReplay, NetworkDecodeOptions{
				ErrorMode: NetworkErrorStrict,
			})
			if strictFrames != nil {
				t.Fatalf("strict mode returned frames: %+v", strictFrames)
			}
			if strictErr == nil {
				t.Fatal("strict mode expected an error")
			}
			var strictNetErr *NetworkDecodeError
			if !errors.As(strictErr, &strictNetErr) {
				t.Fatalf("strict error is %T, want *NetworkDecodeError", strictErr)
			}
			if strictNetErr.Frame != tt.wantStrictFrame || strictNetErr.DecodedFrames != 0 {
				t.Fatalf("strict NetworkDecodeError = %+v, want Frame=%d DecodedFrames=0", strictNetErr, tt.wantStrictFrame)
			}
			if tt.wantErrSubstr != "" && !strings.Contains(strictErr.Error(), tt.wantErrSubstr) {
				t.Fatalf("strict err = %q, want substring %q", strictErr, tt.wantErrSubstr)
			}
			if strictReplay.Frames != nil {
				t.Fatal("strict DecodeNetworkWithOptions mutated replay.Frames")
			}

			bestReplay := tt.buildReplay()
			bestFrames, bestErr := DecodeNetworkWithOptions(bestReplay, NetworkDecodeOptions{
				ErrorMode: NetworkErrorBestEffort,
			})
			if bestErr == nil {
				t.Fatal("best-effort mode expected an error")
			}
			if tt.wantBestNonNilList && bestFrames == nil {
				t.Fatal("best-effort mode returned nil slice, want non-nil frame slice")
			}
			if !tt.wantBestNonNilList && bestFrames != nil {
				t.Fatalf("best-effort setup failure returned frames: %+v", bestFrames)
			}
			if len(bestFrames) != tt.wantBestFrames {
				t.Fatalf("best-effort returned %d frames, want %d", len(bestFrames), tt.wantBestFrames)
			}
			var bestNetErr *NetworkDecodeError
			if !errors.As(bestErr, &bestNetErr) {
				t.Fatalf("best-effort error is %T, want *NetworkDecodeError", bestErr)
			}
			if bestNetErr.Frame != tt.wantBestFrame || bestNetErr.DecodedFrames != tt.wantBestFrames {
				t.Fatalf("best-effort NetworkDecodeError = %+v, want Frame=%d DecodedFrames=%d",
					bestNetErr, tt.wantBestFrame, tt.wantBestFrames)
			}
			if tt.wantErrSubstr != "" && !strings.Contains(bestErr.Error(), tt.wantErrSubstr) {
				t.Fatalf("best-effort err = %q, want substring %q", bestErr, tt.wantErrSubstr)
			}
			if tt.wantErrIs != nil && !errors.Is(bestErr, tt.wantErrIs) {
				t.Fatalf("best-effort err = %v, want errors.Is(%v)", bestErr, tt.wantErrIs)
			}
			if bestReplay.Frames != nil {
				t.Fatal("best-effort DecodeNetworkWithOptions mutated replay.Frames")
			}
		})
	}

	t.Run("clean replay in best-effort mode", func(t *testing.T) {
		replay := networkTestReplay()
		replay.NetworkData = networkTestData()
		frames, err := DecodeNetworkWithOptions(replay, NetworkDecodeOptions{
			ErrorMode: NetworkErrorBestEffort,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(frames) != 3 {
			t.Fatalf("got %d frames, want 3", len(frames))
		}
	})

	t.Run("trailing zero padding validates frame count", func(t *testing.T) {
		buildPadded := func(numFrames int32) *rocket.Replay {
			writer := &networkTestWriter{}
			writer.frame(1.0, 0.1)
			writer.write(0, 1)
			writer.frame(0, 0)
			writer.write(0, 1)

			replay := networkTestReplay()
			replay.Properties["NumFrames"].Value = numFrames
			replay.NetworkData = writer.data
			return replay
		}

		// Valid padding: 17 bytes (136 bits) can hold 2 minimal frames, so NumFrames=2 succeeds in both modes.
		for _, mode := range []NetworkErrorMode{NetworkErrorStrict, NetworkErrorBestEffort} {
			frames, err := DecodeNetworkWithOptions(buildPadded(2), NetworkDecodeOptions{ErrorMode: mode})
			if err != nil {
				t.Fatalf("mode %d with NumFrames=2: unexpected error %v", mode, err)
			}
			if len(frames) != 1 || frames[0].Time != 1.0 {
				t.Fatalf("mode %d with NumFrames=2: got %+v, want 1 frame", mode, frames)
			}
		}

		// Impossible frame count: 17 bytes (136 bits) cannot hold 3 frames (195 bits).
		strictFrames, strictErr := DecodeNetworkWithOptions(buildPadded(3), NetworkDecodeOptions{
			ErrorMode: NetworkErrorStrict,
		})
		if strictFrames != nil || strictErr == nil || !strings.Contains(strictErr.Error(), "NumFrames 3 exceeds network data length") {
			t.Fatalf("strict mode with NumFrames=3: got (%+v, %v)", strictFrames, strictErr)
		}

		bestFrames, bestErr := DecodeNetworkWithOptions(buildPadded(3), NetworkDecodeOptions{
			ErrorMode: NetworkErrorBestEffort,
		})
		if len(bestFrames) != 1 || bestFrames[0].Time != 1.0 {
			t.Fatalf("best-effort mode with NumFrames=3: got %+v, want 1 preserved frame", bestFrames)
		}
		if bestErr == nil || !strings.Contains(bestErr.Error(), "NumFrames 3 exceeds network data length") {
			t.Fatalf("best-effort mode with NumFrames=3: got err %v, want length mismatch", bestErr)
		}
		var netErr *NetworkDecodeError
		if !errors.As(bestErr, &netErr) || netErr.Frame != -1 || netErr.DecodedFrames != 1 {
			t.Fatalf("best-effort NetworkDecodeError = %+v, want Frame=-1 DecodedFrames=1", netErr)
		}
	})
}

func TestParseWithOptionsBestEffortNetwork(t *testing.T) {
	tests := []struct {
		name          string
		buildReplay   func() *rocket.Replay
		wantErrSubstr string
		wantFrame     int
		wantDecoded   int
		wantFramesNil bool
		wantTrajErrIs error
	}{
		{
			name: "unknown attribute preserves header body and prior frames",
			buildReplay: func() *rocket.Replay {
				replay := networkTestReplay()
				replay.NetworkData = networkTestData()
				replay.Objects[2] = "Engine.Actor:Unsupported"
				return replay
			},
			wantErrSubstr: `unsupported attribute "Engine.Actor:Unsupported"`,
			wantFrame:     1,
			wantDecoded:   1,
		},
		{
			name:          "unknown class preserves header body and prior frames",
			buildReplay:   func() *rocket.Replay { return unknownClassAtFrameReplay(1) },
			wantErrSubstr: "has no known class",
			wantFrame:     1,
			wantDecoded:   1,
		},
		{
			name:          "attribute lookup failure still preserves header and body",
			buildReplay:   brokenNetCacheReplay,
			wantErrSubstr: "attribute lookup",
			wantFrame:     -1,
			wantDecoded:   0,
			wantFramesNil: true,
			wantTrajErrIs: rocket.ErrNetworkNotDecoded,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sourceReplay := tt.buildReplay()
			data := encodeReplay(t, sourceReplay)

			strictReplay, strictErr := ParseWithOptions(source.FromBytes(data), ParseOptions{
				DecodeNetwork:    true,
				NetworkErrorMode: NetworkErrorStrict,
			})
			if strictReplay != nil || strictErr == nil {
				t.Fatalf("strict mode got (%v, %v), want (nil, error)", strictReplay, strictErr)
			}

			parsed, err := ParseWithOptions(source.FromBytes(data), ParseOptions{
				DecodeNetwork:    true,
				NetworkErrorMode: NetworkErrorBestEffort,
			})
			if err == nil {
				t.Fatal("best-effort mode expected a network error")
			}
			if parsed == nil {
				t.Fatal("best-effort mode should preserve parsed replay")
			}
			if parsed.HeaderInfo == nil || parsed.HeaderInfo.ClassName != "Replay" {
				t.Fatalf("header was not preserved: %+v", parsed.HeaderInfo)
			}
			if !bytes.Equal(parsed.NetworkData, sourceReplay.NetworkData) {
				t.Fatal("raw NetworkData was not preserved")
			}
			if len(parsed.Objects) != len(sourceReplay.Objects) {
				t.Fatalf("objects count = %d, want %d", len(parsed.Objects), len(sourceReplay.Objects))
			}
			if tt.wantFramesNil {
				if parsed.Frames != nil {
					t.Fatalf("expected nil Frames on setup failure, got %+v", parsed.Frames)
				}
			} else if len(parsed.Frames) != tt.wantDecoded {
				t.Fatalf("got %d preserved frames, want %d", len(parsed.Frames), tt.wantDecoded)
			}
			var netErr *NetworkDecodeError
			if !errors.As(err, &netErr) {
				t.Fatalf("err is %T, want wrapped *NetworkDecodeError", err)
			}
			if netErr.Frame != tt.wantFrame || netErr.DecodedFrames != tt.wantDecoded {
				t.Fatalf("NetworkDecodeError = %+v, want Frame=%d DecodedFrames=%d",
					netErr, tt.wantFrame, tt.wantDecoded)
			}
			if !strings.Contains(err.Error(), tt.wantErrSubstr) {
				t.Fatalf("err = %q, want substring %q", err, tt.wantErrSubstr)
			}
			_, trajErr := parsed.Trajectories()
			if !errors.Is(trajErr, tt.wantTrajErrIs) {
				t.Fatalf("Trajectories() err = %v, want %v", trajErr, tt.wantTrajErrIs)
			}
		})
	}

	t.Run("header CRC failure still returns nil replay in best-effort mode", func(t *testing.T) {
		data := encodeNetworkTestReplay(t, networkTestData())
		data[4] ^= 0xff // Corrupt header CRC.

		parsed, err := ParseWithOptions(source.FromBytes(data), ParseOptions{
			DecodeNetwork:    true,
			NetworkErrorMode: NetworkErrorBestEffort,
		})
		if parsed != nil || err == nil {
			t.Fatalf("got (%v, %v), want (nil, CRC error)", parsed, err)
		}
		var netErr *NetworkDecodeError
		if errors.As(err, &netErr) {
			t.Fatalf("header CRC failure should not wrap *NetworkDecodeError: %v", err)
		}
	})
}

func encodeNetworkTestReplay(t *testing.T, network []byte) []byte {
	t.Helper()
	replay := networkTestReplay()
	replay.NetworkData = network
	return encodeReplay(t, replay)
}

func encodeReplay(t *testing.T, replay *rocket.Replay) []byte {
	t.Helper()
	var header bytes.Buffer
	for _, value := range []uint32{868, 28, 10} {
		writeValue(t, &header, value)
	}
	writeString(t, &header, "Replay")
	for _, name := range []string{"NumFrames", "MaxChannels"} {
		writeString(t, &header, name)
		writeString(t, &header, "IntProperty")
		writeValue(t, &header, uint32(4))
		writeValue(t, &header, uint32(0))
		writeValue(t, &header, replay.Properties[name].Value)
	}
	writeString(t, &header, "None")

	var body bytes.Buffer
	writeValue(t, &body, int32(0))
	writeValue(t, &body, int32(0))
	writeValue(t, &body, int32(len(replay.NetworkData)))
	body.Write(replay.NetworkData)
	for i := 0; i < 3; i++ {
		writeValue(t, &body, int32(0))
	}
	writeValue(t, &body, int32(len(replay.Objects)))
	for _, name := range replay.Objects {
		writeString(t, &body, name)
	}
	writeValue(t, &body, int32(0))
	writeValue(t, &body, int32(len(replay.ClassIndices)))
	for _, class := range replay.ClassIndices {
		writeString(t, &body, class.Class)
		writeValue(t, &body, class.Index)
	}
	writeValue(t, &body, int32(len(replay.NetCache)))
	for _, class := range replay.NetCache {
		writeValue(t, &body, class.ObjectIndex)
		writeValue(t, &body, class.ParentID)
		writeValue(t, &body, class.CacheID)
		writeValue(t, &body, int32(len(class.Properties)))
		for _, property := range class.Properties {
			writeValue(t, &body, property.ObjectIndex)
			writeValue(t, &body, property.StreamID)
		}
	}
	var data bytes.Buffer
	writeValue(t, &data, int32(header.Len()))
	writeValue(t, &data, replayCRC32(header.Bytes()))
	data.Write(header.Bytes())
	writeValue(t, &data, int32(body.Len()))
	writeValue(t, &data, replayCRC32(body.Bytes()))
	data.Write(body.Bytes())
	return data.Bytes()
}
