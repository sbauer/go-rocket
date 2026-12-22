'use strict';

const assert = require('node:assert/strict');
const test = require('node:test');
const { createPlayback, poseAt } = require('./playback.js');
const { hasStandardField, viewSize } = require('./field.js');
const { axes, hull } = require('./renderer.js');

const SCALE = 1000;
const HALF = Math.SQRT1_2 * SCALE;

// track builds a track from [time, position, velocity, rotation] samples.
function track(end, samples, extra = {}) {
  return {
    kind: 'car', player: 0, team: 0, end,
    t: samples.map(([t]) => t),
    p: samples.flatMap(([, p]) => p),
    v: samples.flatMap(([, , v]) => v),
    q: samples.flatMap(([, , , q]) => q || [0, 0, 0, SCALE]),
    ...extra,
  };
}

function match(tracks, extra = {}) {
  return { map: 'Stadium_P', duration: 1000, tracks, score: [{ t: 0, blue: 0, orange: 0 }], ...extra };
}

function near(actual, expected, tolerance = 1e-6) {
  assert.equal(actual.length, expected.length);
  actual.forEach((value, i) => assert.ok(Math.abs(value - expected[i]) <= tolerance, `${actual} is not near ${expected}`));
}

test('poses pass through every sample', () => {
  const samples = [
    [0, [0, 0, 17], [900, 0, 0], [0, 0, 0, SCALE]],
    [50, [40, 5, 30], [700, 300, 200], [0, 0, HALF, HALF]],
    [120, [90, 30, 60], [500, 500, -100], [HALF, 0, 0, HALF]],
    [900, [400, 90, 17], [0, 0, 0], [0, 0, 0, SCALE]],
  ];
  const car = track(1000, samples);
  for (const [t, p, , q] of samples) {
    const pose = poseAt(car, t);
    near(pose.position, p);
    near(pose.rotation, q.map((value) => value / SCALE), 1e-3);
  }
  near(poseAt(car, 1000).position, [400, 90, 17]);
});

test('positions follow the velocity between samples', () => {
  const steady = track(100, [[0, [0, 0, 0], [1000, 0, 0]], [100, [100, 0, 0], [1000, 0, 0]]]);
  near(poseAt(steady, 30).position, [30, 0, 0]);
  // From rest to 1000 uu/s at a constant acceleration.
  const faster = track(100, [[0, [0, 0, 0], [0, 0, 0]], [100, [50, 0, 0], [1000, 0, 0]]]);
  near(poseAt(faster, 50).position, [12.5, 0, 0]);
});

test('rotations turn the short way at a constant rate', () => {
  const quarter = track(100, [[0, [0, 0, 0], [0, 0, 0], [0, 0, 0, SCALE]], [100, [0, 0, 0], [0, 0, 0], [0, 0, -HALF, -HALF]]]);
  const angle = (time) => {
    const { forward } = axes(poseAt(quarter, time).rotation);
    return (Math.atan2(forward[1], forward[0]) * 180) / Math.PI;
  };
  near([angle(0), angle(20), angle(50), angle(100)], [0, 18, 45, 90], 0.01);
});

test('an actor stays still in a long gap until it has to move', () => {
  const ball = track(3000, [[0, [0, 0, 93], [0, 0, 0]], [2000, [100, 0, 93], [1000, 0, 0]]]);
  near(poseAt(ball, 1890).position, [0, 0, 93]);
  near(poseAt(ball, 1950).position, [50, 0, 93]);
  near(poseAt(ball, 2000).position, [100, 0, 93]);
  const stopped = track(3000, [[0, [0, 0, 0], [0, 0, 0]], [2000, [5, 0, 0], [0, 0, 0]]]);
  near(poseAt(stopped, 1999).position, [0, 0, 0]);
});

test('a moving actor keeps moving in a long gap', () => {
  // Speeding up evenly from 1000 to 2000 uu/s.
  const car = track(3000, [[0, [0, 0, 17], [1000, 0, 0]], [2000, [3000, 0, 17], [2000, 0, 0]]]);
  for (const time of [1, 500, 1000, 1500]) {
    near(poseAt(car, time).position, [time + (time * time) / 4000, 0, 17], 1e-6);
  }
  const braking = track(3000, [[0, [0, 0, 17], [1000, 0, 0]], [1000, [500, 0, 17], [0, 0, 0]]]);
  near(poseAt(braking, 500).position, [375, 0, 17]);
});

test('an actor makes no detour when the game freezes', () => {
  const frozen = track(12000, [[0, [50, 0, 17], [1800, 0, 0]], [10000, [50, 0, 17], [1800, 0, 0]]]);
  const nudged = track(12000, [[0, [50, 0, 17], [1800, 0, 0]], [10000, [60, 0, 17], [1800, 0, 0]]]);
  for (let time = 0; time <= 10000; time += 500) {
    near(poseAt(frozen, time).position, [50, 0, 17]);
    near(poseAt(nudged, time).position, [55, 0, 17], 10);
  }
});

test('an actor does not slide when it jumps', () => {
  const jump = track(200, [[0, [0, 0, 0], [1000, 0, 0]], [50, [3000, 0, 0], [1000, 0, 0]], [100, [3050, 0, 0], [1000, 0, 0]]]);
  near(poseAt(jump, 49.9).position, [0, 0, 0]);
  near(poseAt(jump, 50).position, [3000, 0, 0]);
  near(poseAt(jump, 75).position, [3025, 0, 0]);
  // The new speed cannot explain the distance across a long gap either.
  const lost = track(2000, [[0, [0, 0, 0], [500, 0, 0]], [1000, [5000, 0, 0], [500, 0, 0]]]);
  near(poseAt(lost, 999).position, [0, 0, 0]);
  near(poseAt(lost, 1000).position, [5000, 0, 0]);
});

test('the last of several samples at one time applies', () => {
  const car = track(200, [[0, [0, 0, 0], [0, 0, 0]], [100, [10, 0, 0], [0, 0, 0]], [100, [20, 0, 0], [0, 0, 0]], [200, [30, 0, 0], [0, 0, 0]]]);
  near(poseAt(car, 100).position, [20, 0, 0]);
  near(poseAt(track(0, [[0, [1, 2, 3], [0, 0, 0]], [0, [4, 5, 6], [0, 0, 0]]]), 0).position, [4, 5, 6]);
});

test('tracks do not overlap or connect at a cut', () => {
  const still = [0, 0, 0];
  const { stateAt } = createPlayback(match([
    track(500, [[0, [1, 0, 0], still], [450, [2, 0, 0], still]]),
    track(1000, [[500, [900, 0, 0], still]]),
    track(400, [[100, [0, 0, 93], still]], { kind: 'ball', player: null, team: null }),
  ]));
  assert.deepEqual(stateAt(499.9).cars.map((car) => car.position[0]), [2]);
  assert.deepEqual(stateAt(500).cars.map((car) => car.position[0]), [900]);
  assert.deepEqual([0, 100, 399, 400].map((time) => stateAt(time).balls.length), [0, 1, 1, 0]);
  assert.equal(stateAt(1000).cars.length, 1, 'cars stay on the field at the end');
});

test('the state depends only on the time', () => {
  const { stateAt } = createPlayback(match(
    [track(1000, [[0, [0, 0, 0], [100, 0, 0]], [250, [25, 0, 0], [100, 0, 0]], [500, [50, 0, 0], [100, 0, 0]]])],
    { score: [{ t: 0, blue: 0, orange: 0 }, { t: 300, blue: 1, orange: 0 }, { t: 700, blue: 1, orange: 1 }] },
  ));
  const times = [0, 299, 300, 699, 700, 1000];
  const forward = times.map(stateAt);
  const backward = [...times].reverse().map(stateAt).reverse();
  assert.deepEqual(forward, backward);
  assert.deepEqual(forward.map(({ score }) => `${score.blue}-${score.orange}`), ['0-0', '0-0', '1-0', '1-0', '1-1', '1-1']);
  assert.deepEqual([stateAt(-50).time, stateAt(5000).time], [0, 1000]);
});

test('axes are perpendicular and turn from +X to +Y', () => {
  const { forward, right, up } = axes([0, 0, Math.SQRT1_2, Math.SQRT1_2]);
  near(forward, [0, 1, 0]);
  near(right, [-1, 0, 0]);
  near(up, [0, 0, 1]);
});

test('hull keeps only the outline', () => {
  const outline = hull([[0, 0], [2, 0], [1, 1], [2, 2], [0, 2], [1, 0]]);
  assert.deepEqual(outline.map(String).sort(), ['0,0', '0,2', '2,0', '2,2']);
});

test('the view covers the whole field', () => {
  assert.ok(hasStandardField('EuroStadium_Night_P'));
  for (const map of ['HoopsStadium_P', 'ShatterShot_P', 'ThrowbackStadium_P', 'Labs_Octagon_P', 'NeoTokyo_P', 'Wasteland_Night_P', '']) {
    assert.ok(!hasStandardField(map), map);
  }
  const far = [track(0, [[0, [-9000, 20000, 0], [0, 0, 0]]])];
  const standard = viewSize(match(far));
  assert.ok(standard.x > 4096 && standard.x < 5000 && standard.y > 6000 && standard.y < 7000);
  const other = viewSize(match(far, { map: 'KO_Quadron_P' }));
  assert.ok(other.x > 9000 && other.y > 20000);
});
