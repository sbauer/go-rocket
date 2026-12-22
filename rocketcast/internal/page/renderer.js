'use strict';

// The renderer draws the match from above, with +Y to the right and +X up, so
// blue defends the left goal.

const COLORS = {
  apron: '#2c5d40', turf: '#3d7a4f', stripe: '#458658', line: 'rgba(255, 255, 255, 0.75)',
  blue: '#2a6fe8', orange: '#f5761a', none: '#8b979e',
  blueTag: '#1a4fb0', orangeTag: '#b34700', noneTag: '#4c585f',
  outline: '#ffffff', cabin: '#14212b', shadow: '#0c2417',
};
const FONT = '"Avenir Next Condensed", Bahnschrift, "Roboto Condensed", "Arial Narrow", sans-serif';

// Half the length, width and height of a car, and the radius of the ball.
const CAR = [59, 42, 18];
const BALL_RADIUS = 92;
const CEILING = 2044;

const TRAIL_STEP = 25;
const TRAIL_STEPS = 24;

function teamName(team) {
  return team === 0 ? 'blue' : team === 1 ? 'orange' : 'none';
}

function createRenderer(canvas, timeline) {
  const context = canvas.getContext('2d');
  const view = viewSize(timeline);
  const pitch = document.createElement('canvas');
  const tagShifts = new Map(); // How far each player's tag has moved up from its car.
  const tagTexts = new Map();
  let width = 0;
  let height = 0;
  let scale = 1;
  let lastTime = null;

  function resize() {
    const ratio = window.devicePixelRatio || 1;
    width = canvas.clientWidth;
    height = canvas.clientHeight;
    scale = width / (2 * view.y);
    for (const target of [canvas, pitch]) {
      target.width = Math.round(width * ratio);
      target.height = Math.round(height * ratio);
      target.getContext('2d').setTransform(ratio, 0, 0, ratio, 0, 0);
    }
    tagTexts.clear();
    lastTime = null;
    drawPitch(pitch.getContext('2d'));
  }

  const screenX = (y) => width / 2 + y * scale;
  const screenY = (x) => height / 2 - x * scale;

  function drawPitch(c) {
    const field = STANDARD_FIELD;
    c.fillStyle = COLORS.apron;
    c.fillRect(0, 0, width, height);

    const outline = new Path2D();
    const { x, y, corner } = field;
    [[x - corner, -y], [x, corner - y], [x, y - corner], [x - corner, y],
      [corner - x, y], [-x, y - corner], [-x, corner - y], [corner - x, -y]]
      .forEach(([px, py], i) => outline[i ? 'lineTo' : 'moveTo'](screenX(py), screenY(px)));
    outline.closePath();

    c.save();
    c.clip(outline);
    c.fillStyle = COLORS.turf;
    c.fillRect(0, 0, width, height);
    c.fillStyle = COLORS.stripe;
    const stripe = (2 * y) / 16;
    for (let i = 0; i < 16; i += 2) {
      c.fillRect(screenX(-y + i * stripe), 0, stripe * scale, height);
    }
    c.restore();

    c.strokeStyle = COLORS.line;
    c.lineWidth = Math.max(1.5, 24 * scale);
    c.beginPath();
    c.moveTo(screenX(0), screenY(x));
    c.lineTo(screenX(0), screenY(-x));
    c.moveTo(screenX(field.circle), screenY(0));
    c.arc(screenX(0), screenY(0), field.circle * scale, 0, 2 * Math.PI);
    c.stroke();

    // Each half's wall and goal have the color of the team that defends it.
    for (const side of [-1, 1]) {
      const color = side < 0 ? COLORS.blue : COLORS.orange;
      const left = screenX(side < 0 ? -field.goalY : y);
      const top = screenY(field.goalX);
      const depth = (field.goalY - y) * scale;
      const mouth = 2 * field.goalX * scale;
      c.save();
      c.beginPath();
      c.rect(side < 0 ? 0 : width / 2, 0, width / 2, height);
      c.clip();
      c.lineWidth = Math.max(3, 60 * scale);
      c.strokeStyle = color;
      c.stroke(outline);
      c.globalAlpha = 0.45;
      c.fillStyle = color;
      c.fillRect(left, top, depth, mouth);
      c.globalAlpha = 1;
      c.lineWidth = Math.max(2, 36 * scale);
      c.strokeRect(left, top, depth, mouth);
      c.restore();
      c.beginPath();
      c.moveTo(screenX(side * y), top);
      c.lineTo(screenX(side * y), top + mouth);
      c.stroke();
    }
  }

  // Higher objects are drawn larger, and their shadows further away.
  const lift = (z) => 1 + 0.5 * Math.min(1, Math.max(0, z) / CEILING);
  const shadowShift = (z) => Math.max(0, z) * 0.3 * scale;

  function ballRadius(z) {
    return Math.max(7, 1.3 * BALL_RADIUS * scale) * lift(z);
  }

  function carScale(z) {
    return Math.max(2.4 * scale, 11 / CAR[0]) * lift(z);
  }

  // carShape returns the outline of a car seen from above and, if its roof is
  // visible, its cabin. Flips and wall drives change both.
  function carShape(car) {
    const { forward, right, up } = axes(car.rotation);
    const size = carScale(car.position[2]);
    const cx = screenX(car.position[1]);
    const cy = screenY(car.position[0]);
    const point = (f, r, u) => {
      const along = [0, 1].map((i) => forward[i] * f * CAR[0] + right[i] * r * CAR[1] + up[i] * u * CAR[2]);
      return [cx + along[1] * size, cy - along[0] * size];
    };
    const corners = [];
    for (const u of [-1, 1]) {
      corners.push(point(-1, -1, u), point(-1, 1, u), point(0.35, 1, u), point(0.35, -1, u));
      corners.push(point(1, 0.5, u), point(1, -0.5, u));
    }
    const cabin = up[2] > 0.1 &&
      [point(-0.6, -0.65, 1), point(-0.6, 0.65, 1), point(0.2, 0.65, 1), point(0.2, -0.65, 1)];
    return { body: hull(corners), cabin };
  }

  function fillShape(points, color, dx = 0, dy = 0) {
    context.beginPath();
    points.forEach(([x, y], i) => context[i ? 'lineTo' : 'moveTo'](x + dx, y + dy));
    context.closePath();
    context.fillStyle = color;
    context.fill();
  }

  function drawTrail(ball, time) {
    let previous = ball.position;
    context.strokeStyle = '#ffffff';
    context.lineCap = 'round';
    for (let step = 1; step <= TRAIL_STEPS && time - step * TRAIL_STEP >= ball.track.t[0]; step++) {
      const { position } = poseAt(ball.track, time - step * TRAIL_STEP);
      if (isJump(position, previous, TRAIL_STEP)) break;
      const left = 1 - step / (TRAIL_STEPS + 1);
      context.globalAlpha = 0.5 * left;
      context.lineWidth = 1.7 * ballRadius(position[2]) * left;
      context.beginPath();
      context.moveTo(screenX(previous[1]), screenY(previous[0]));
      context.lineTo(screenX(position[1]), screenY(position[0]));
      context.stroke();
      previous = position;
    }
    context.globalAlpha = 1;
  }

  const tagSize = () => (width < 600 ? 11 : 14);

  // tagText returns a player's name, cut short if it is very long.
  function tagText(player) {
    if (!tagTexts.has(player)) {
      let letters = Array.from(timeline.players[player].name);
      let text = letters.join('');
      while (letters.length > 1 && context.measureText(text).width > tagSize() * 10) {
        letters = letters.slice(0, -1);
        text = `${letters.join('').trimEnd()}…`;
      }
      tagTexts.set(player, { text, width: context.measureText(text).width });
    }
    return tagTexts.get(player);
  }

  function drawTags(cars, moved) {
    const size = tagSize();
    context.font = `600 ${size}px ${FONT}`;
    context.textAlign = 'center';
    context.textBaseline = 'middle';
    const tagHeight = size + 6;
    const top = tagHeight / 2 + 2;
    const tags = cars.filter((car) => car.player !== null).map((car) => {
      const text = tagText(car.player);
      const tagWidth = text.width + 12;
      const x = Math.max(tagWidth / 2 + 2, Math.min(width - tagWidth / 2 - 2, screenX(car.position[1])));
      const y = screenY(car.position[0]);
      const away = CAR[0] * carScale(car.position[2]) + tagHeight / 2 + 2;
      return { car, text, x, y: Math.max(top, y - away), below: Math.max(top, y + away), width: tagWidth };
    });

    tags.sort((a, b) => b.y - a.y || a.car.player - b.car.player);
    placeTags(tags, tagHeight + 2, top);
    const shown = new Set();
    for (const tag of tags) {
      const { car, text } = tag;
      const wanted = tag.y - tag.target;
      const shift = tagShifts.get(car.player);
      // Moving gradually avoids flicker when tags change places.
      const next = moved === null || shift === undefined ? wanted : shift + (wanted - shift) * (1 - Math.exp(-moved / 90));
      tagShifts.set(car.player, next);
      shown.add(car.player);
      const y = Math.max(top, tag.y - next);
      context.fillStyle = COLORS[`${teamName(car.team)}Tag`];
      context.beginPath();
      context.rect(tag.x - tag.width / 2, y - tagHeight / 2, tag.width, tagHeight);
      context.fill();
      context.fillStyle = '#ffffff';
      context.fillText(text.text, tag.x, y + 0.5);
    }
    for (const player of tagShifts.keys()) {
      if (!shown.has(player)) tagShifts.delete(player);
    }
  }

  function render(state) {
    const elapsed = state.time - lastTime;
    const moved = lastTime !== null && elapsed >= 0 && elapsed < 500 ? elapsed : null; // Null after a jump.
    lastTime = state.time;
    if (!canvas.width || !canvas.height) return; // A tiny window has no room for the field.

    context.drawImage(pitch, 0, 0, width, height);
    const cars = state.cars.map((car) => ({ ...car, ...carShape(car) }))
      .sort((a, b) => a.position[2] - b.position[2]);

    context.globalAlpha = 0.35;
    for (const car of cars) {
      const shift = shadowShift(car.position[2]) + 2;
      fillShape(car.body, COLORS.shadow, shift, shift);
    }
    for (const ball of state.balls) {
      const shift = shadowShift(ball.position[2] - BALL_RADIUS) + 3;
      drawCircle(ball.position, ballRadius(0), COLORS.shadow, shift);
    }
    context.globalAlpha = 1;

    for (const ball of state.balls) drawTrail(ball, state.time);
    for (const car of cars) {
      fillShape(car.body, COLORS[teamName(car.team)]);
      context.lineJoin = 'round';
      context.lineWidth = 1.5;
      context.strokeStyle = COLORS.outline;
      context.stroke();
      if (car.cabin) fillShape(car.cabin, COLORS.cabin);
    }
    drawTags(cars, moved);
    for (const ball of state.balls) {
      drawCircle(ball.position, ballRadius(ball.position[2]), '#ffffff', 0);
      context.lineWidth = 2;
      context.strokeStyle = COLORS.cabin;
      context.stroke();
    }
  }

  function drawCircle(position, radius, color, shift) {
    context.beginPath();
    context.arc(screenX(position[1]) + shift, screenY(position[0]) + shift, radius, 0, 2 * Math.PI);
    context.fillStyle = color;
    context.fill();
  }

  canvas.style.aspectRatio = `${view.y} / ${view.x}`;
  return { render, resize, aspect: view.y / view.x };
}

// placeTags sets the target height of each tag so that none overlap. Earlier
// tags keep their place, and later ones move up, or below their car if there is
// no room above.
function placeTags(tags, spacing, top) {
  tags.forEach((tag, i) => {
    const others = tags.slice(0, i)
      .filter((other) => Math.abs(other.x - tag.x) < (other.width + tag.width) / 2 + 2)
      .sort((a, b) => b.target - a.target);
    tag.target = tag.y;
    for (const other of others) {
      if (Math.abs(tag.target - other.target) < spacing) tag.target = other.target - spacing;
    }
    if (tag.target >= top) return;
    tag.target = tag.below;
    for (const other of others.reverse()) {
      if (Math.abs(tag.target - other.target) < spacing) tag.target = other.target + spacing;
    }
  });
}

// axes returns the directions of a rotated car in world coordinates.
function axes([x, y, z, w]) {
  return {
    forward: [1 - 2 * (y * y + z * z), 2 * (x * y + w * z), 2 * (x * z - w * y)],
    right: [2 * (x * y - w * z), 1 - 2 * (x * x + z * z), 2 * (y * z + w * x)],
    up: [2 * (x * z + w * y), 2 * (y * z - w * x), 1 - 2 * (x * x + y * y)],
  };
}

// hull returns the convex outline of points.
function hull(points) {
  const sorted = [...points].sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const half = (list) => {
    const kept = [];
    for (const p of list) {
      while (kept.length > 1) {
        const [a, b] = kept.slice(-2);
        if ((b[0] - a[0]) * (p[1] - a[1]) - (b[1] - a[1]) * (p[0] - a[0]) > 0) break;
        kept.pop();
      }
      kept.push(p);
    }
    return kept.slice(0, -1);
  };
  return [...half(sorted), ...half(sorted.reverse())];
}

if (typeof module !== 'undefined') module.exports = { axes, createRenderer, hull };
