'use strict';

(() => {
  const element = (id) => document.getElementById(id);
  const timeline = JSON.parse(element('timeline').textContent);
  const playback = createPlayback(timeline);
  const renderer = createRenderer(element('field'), timeline);
  const button = element('play');
  const scrubber = element('scrubber');
  const speed = element('speed');

  let time = 0;
  let playing = false;
  let changed = false; // The first resize shows the start.
  let lastFrame = null;

  function clockText(milliseconds) {
    const seconds = Math.floor(milliseconds / 1000);
    return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
  }

  function setText(target, text) {
    if (target.textContent !== text) target.textContent = text;
  }

  function setPlaying(next) {
    if (next && time >= playback.duration) time = 0;
    playing = next;
    button.classList.toggle('playing', playing);
    button.setAttribute('aria-label', playing ? 'Pause' : 'Play');
  }

  function show() {
    const state = playback.stateAt(time);
    renderer.render(state);
    setText(element('blue'), String(state.score.blue));
    setText(element('orange'), String(state.score.orange));
    setText(element('time'), clockText(time));
    scrubber.value = time;
    scrubber.setAttribute('aria-valuetext', `${clockText(time)} of ${clockText(playback.duration)}`);
    scrubber.style.setProperty('--played', `${playback.duration ? (100 * time) / playback.duration : 0}%`);
  }

  function frame(now) {
    // A hidden tab gets no frames, and playback should not skip that time.
    const elapsed = lastFrame === null ? 0 : Math.min(100, now - lastFrame);
    lastFrame = now;
    if (playing) {
      time = Math.min(playback.duration, time + elapsed * Number(speed.value));
      changed = true;
      if (time >= playback.duration) setPlaying(false);
    }
    if (changed) {
      changed = false;
      show();
    }
    requestAnimationFrame(frame);
  }

  button.addEventListener('click', () => setPlaying(!playing));
  scrubber.max = playback.duration;
  scrubber.addEventListener('input', () => {
    time = Number(scrubber.value);
    changed = true;
  });
  setText(element('duration'), clockText(playback.duration));
  element('notice').hidden = hasStandardField(timeline.map);

  document.documentElement.style.setProperty('--aspect', renderer.aspect);
  new ResizeObserver(() => {
    renderer.resize();
    show();
  }).observe(element('field'));
  setPlaying(!matchMedia('(prefers-reduced-motion: reduce)').matches);
  requestAnimationFrame(frame);
})();
