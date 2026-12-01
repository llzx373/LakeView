import test from 'node:test';
import assert from 'node:assert/strict';
import { animationProgress, cameraEase, cameraHomeDurationMs, cameraTheta, logoHomeDurationMs, minimumArcOffset, returningLogoSize } from './animationTiming.ts';

test('动画进度使用绝对时间，不受帧间隔影响', () => {
  for (const frameMs of [16, 33, 50, 100, 250]) {
    let now = 1000;
    const startedAt = now;
    while (now - startedAt < logoHomeDurationMs) now += frameMs;
    assert.equal(animationProgress(startedAt, logoHomeDurationMs, now), 1);
    assert.equal(returningLogoSize(88, 40, startedAt, logoHomeDurationMs, now), 40);
  }
});

test('相机返回在真实 1300ms 时完成', () => {
  const startedAt = 5000;
  assert.equal(animationProgress(startedAt, cameraHomeDurationMs, startedAt + 1299) < 1, true);
  assert.equal(animationProgress(startedAt, cameraHomeDurationMs, startedAt + 1300), 1);
});

test('图标返回在真实 220ms 时从当前尺寸到达全景尺寸', () => {
  const startedAt = 8000;
  assert.equal(returningLogoSize(88, 40, startedAt, logoHomeDurationMs, startedAt), 88);
  assert.ok(returningLogoSize(88, 40, startedAt, logoHomeDurationMs, startedAt + 55) < 70);
  assert.equal(returningLogoSize(88, 40, startedAt, logoHomeDurationMs, startedAt + 220), 40);
});

test('减少动态效果的零时长立即完成', () => {
  assert.equal(animationProgress(100, 0, 100), 1);
  assert.equal(returningLogoSize(88, 40, 100, 0, 100), 40);
});

test('只有返回使用缓出曲线，聚焦保留缓入缓出', () => {
  assert.ok(cameraEase(.25, true) > .5);
  assert.ok(cameraEase(.25, false) < .1);
  assert.equal(cameraEase(1, true), 1);
  assert.equal(cameraEase(1, false), 1);
});

test('最小弧度只改变中间路径，返回终点严格等于默认方向', () => {
  const start = .2;
  const end = 0;
  const arc = minimumArcOffset(start, end, 1, .58);
  assert.ok(arc > 0);
  assert.equal(cameraTheta(start, end, 0, arc), start);
  assert.ok(cameraTheta(start, end, .5, arc) > start);
  assert.equal(cameraTheta(start, end, 1, arc), end);
});

test('超过最小弧度时不额外修改路径', () => {
  assert.equal(minimumArcOffset(-1, .4, 1, .58), 0);
  assert.ok(Math.abs(cameraTheta(-1, .4, .5, 0) - -.3) < 1e-12);
});
