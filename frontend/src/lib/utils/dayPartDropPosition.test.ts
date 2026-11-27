import { describe, expect, it } from 'vitest';
import { positionDayPartDropBar } from './dayPartDropPosition';

const viewport = { width: 1000, height: 1400 };
const bar = { width: 360, height: 90 };

describe('positionDayPartDropBar', () => {
	it('opens just above the pointer even far down a tall viewport', () => {
		expect(positionDayPartDropBar({ x: 500, y: 1100 }, bar, viewport, null)).toEqual({
			x: 320,
			y: 994
		});
	});

	it('stays put while the pointer crosses the gap and enters a drop target', () => {
		const position = positionDayPartDropBar({ x: 500, y: 1100 }, bar, viewport, null);
		for (const y of [1095, 1088, 1084, 1050, 1000]) {
			expect(positionDayPartDropBar({ x: 560, y }, bar, viewport, position)).toBe(position);
		}
	});

	it('follows the pointer when it leaves the bar and its approach area', () => {
		const position = positionDayPartDropBar({ x: 500, y: 300 }, bar, viewport, null);
		expect(positionDayPartDropBar({ x: 800, y: 900 }, bar, viewport, position)).toEqual({
			x: 620,
			y: 794
		});
	});

	it('flips below the pointer near the top and stays inside the sides', () => {
		expect(positionDayPartDropBar({ x: 990, y: 30 }, bar, viewport, null)).toEqual({
			x: 632,
			y: 46
		});
		expect(positionDayPartDropBar({ x: 2, y: 1399 }, bar, viewport, null)).toEqual({
			x: 8,
			y: 1293
		});
	});
});
