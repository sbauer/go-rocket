'use strict';

// Playback turns a timeline into the state of the match at any time. It knows
// nothing about drawing. Times are in milliseconds.

// Actors that rest send no updates, so a longer gap after hardly any speed says
// little about when the next movement began. Some recordings also have long gaps
// while actors move.
const MAX_GAP = 300;
const REST_SPEED = 100;

// Nothing moves faster than this in Unreal units per second, so a longer step
// between samples is a jump and not a movement.
const MAX_SPEED = 8000;

function createPlayback(timeline) {
  const { duration, tracks, score } = timeline;

  function isVisible(track, time) {
    return time >= track.t[0] && (time < track.end || (time === track.end && track.end === duration));
  }

  function stateAt(time) {
    time = Math.max(0, Math.min(duration, time));
    const state = { time, score: lastAt(score, time), cars: [], balls: [] };
    for (const track of tracks) {
      if (!isVisible(track, time)) continue;
      const pose = poseAt(track, time);
      if (track.kind === 'car') {
        state.cars.push({ track, player: track.player, team: track.team, ...pose });
      } else {
        state.balls.push({ track, ...pose });
      }
    }
    return state;
  }

  return { duration, stateAt };
}

// lastAt returns the entry that holds at a time from a list of changes.
function lastAt(changes, time) {
  const index = lastIndex(changes.length, (i) => changes[i].t <= time);
  return index < 0 ? null : changes[index];
}

// lastIndex returns the last index that holds, given that all before it do.
function lastIndex(length, holds) {
  let low = 0;
  let high = length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (holds(middle)) low = middle + 1;
    else high = middle;
  }
  return low - 1;
}

// poseAt returns the position and rotation of a track, which passes through
// each of its samples.
function poseAt(track, time) {
  const times = track.t;
  const i = Math.max(0, lastIndex(times.length, (n) => times[n] <= time));
  const from = vectorAt(track.p, i);
  if (i === times.length - 1 || time <= times[i]) {
    return { position: from, rotation: rotationAt(track.q, i) };
  }

  const to = vectorAt(track.p, i + 1);
  const gap = times[i + 1] - times[i];
  if (isJump(from, to, gap)) return { position: from, rotation: rotationAt(track.q, i) };
  let velocity = vectorAt(track.v, i);
  let nextVelocity = vectorAt(track.v, i + 1);
  let progress = (time - times[i]) / gap;
  let position;
  if (gap > MAX_GAP) {
    const moving = length(velocity) >= REST_SPEED;
    const speed = Math.max(moving ? length(velocity) : 0, length(nextVelocity));
    const travel = speed > 0 ? (1000 * distance(from, to)) / speed : 0;
    if (travel === 0 || travel > 2 * gap) {
      // It did not move, or could not have made it in time, so how it got there
      // is unknown.
      progress = 0;
      position = from;
    } else if (moving) {
      // Without a limit, an actor that hardly gets anywhere would make a detour,
      // such as when the game freezes and the speeds on both sides are high.
      const limit = (3000 * distance(from, to)) / gap;
      velocity = shorten(velocity, limit);
      nextVelocity = shorten(nextVelocity, limit);
    } else {
      progress = Math.max(0, 1 - (times[i + 1] - time) / Math.min(gap, travel));
      position = from.map((value, axis) => value + (to[axis] - value) * progress);
    }
  }
  position = position || hermite(from, velocity, to, nextVelocity, gap / 1000, progress);
  return { position, rotation: slerp(rotationAt(track.q, i), rotationAt(track.q, i + 1), progress) };
}

function isJump(from, to, milliseconds) {
  return 1000 * distance(from, to) > MAX_SPEED * milliseconds;
}

function vectorAt(values, i) {
  return [values[i * 3], values[i * 3 + 1], values[i * 3 + 2]];
}

function rotationAt(values, i) {
  const rotation = [values[i * 4], values[i * 4 + 1], values[i * 4 + 2], values[i * 4 + 3]];
  const size = Math.hypot(...rotation);
  return size > 0 ? rotation.map((value) => value / size) : [0, 0, 0, 1];
}

function length(v) {
  return Math.hypot(v[0], v[1], v[2]);
}

function shorten(v, limit) {
  const factor = Math.min(1, limit / (length(v) || 1));
  return v.map((value) => value * factor);
}

function distance(a, b) {
  return Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]);
}

// hermite follows a cubic curve that matches the position and velocity at both
// ends. Velocities are per second, and s goes from 0 to 1.
function hermite(from, fromVelocity, to, toVelocity, seconds, s) {
  const s2 = s * s;
  const s3 = s2 * s;
  return from.map((value, axis) =>
    (2 * s3 - 3 * s2 + 1) * value + (3 * s2 - 2 * s3) * to[axis] +
    ((s3 - 2 * s2 + s) * fromVelocity[axis] + (s3 - s2) * toVelocity[axis]) * seconds);
}

// slerp turns from one rotation to another at a constant rate, the short way.
function slerp(from, to, s) {
  let dot = from.reduce((sum, value, i) => sum + value * to[i], 0);
  const sign = dot < 0 ? -1 : 1;
  dot *= sign;
  let a = 1 - s;
  let b = s;
  if (dot < 0.9995) {
    const angle = Math.acos(dot);
    a = Math.sin((1 - s) * angle) / Math.sin(angle);
    b = Math.sin(s * angle) / Math.sin(angle);
  }
  const mixed = from.map((value, i) => a * value + b * sign * to[i]);
  const size = Math.hypot(...mixed);
  return mixed.map((value) => value / size);
}

if (typeof module !== 'undefined') module.exports = { createPlayback, isJump, poseAt };
