import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	cancelTouchDrag,
	clearSectionDrag,
	clearTaskDrag,
	endTouchDrag,
	hasDragKind,
	initPointerDrag,
	initTouchDrag,
	readDraggedSection,
	readDraggedTask,
	setSectionDrag,
	setTaskDrag,
	setTouchDayPartDragListener,
	setTouchTaskDragListener,
	updateTouchDrag
} from './dnd';

// jsdom has no TouchEvent constructor: build a plain Event carrying the touch
// lists the module reads.
function touchEvent(type: string, x: number, y: number, touches = 1): TouchEvent {
	const e = new Event(type, { bubbles: true, cancelable: true });
	const list = Array.from({ length: touches }, () => ({ clientX: x, clientY: y }));
	Object.defineProperty(e, 'touches', { value: list });
	Object.defineProperty(e, 'changedTouches', { value: [{ clientX: x, clientY: y }] });
	return e as unknown as TouchEvent;
}

function scrollBlocked(): boolean {
	const move = touchEvent('touchmove', 0, 0);
	window.dispatchEvent(move);
	return move.defaultPrevented;
}

function ghosts(): number {
	// The ghost is the only body-level clone of the row.
	return document.body.querySelectorAll(':scope > .row').length;
}

let row: HTMLElement;

function armDragOn(el: HTMLElement): void {
	initTouchDrag(touchEvent('touchstart', 10, 10), 1, el);
	vi.advanceTimersByTime(400);
}

beforeEach(() => {
	vi.useFakeTimers();
	document.elementFromPoint = () => null;
	row = document.createElement('div');
	row.className = 'row';
	row.dataset.taskId = '1';
	const list = document.createElement('div');
	list.appendChild(row);
	document.body.appendChild(list);
});

afterEach(() => {
	cancelTouchDrag();
	document.body.innerHTML = '';
	vi.useRealTimers();
});

// jsdom has no DataTransfer either: build a drag event with the pieces the
// module reads and an optional set of exposed types.
function dragEvent(types: string[], data: Record<string, string> = {}): DragEvent {
	const store = new Map(Object.entries(data));
	const dataTransfer = {
		types,
		setData: (type: string, value: string) => store.set(type, value),
		getData: (type: string) => store.get(type) ?? ''
	};
	return { dataTransfer } as unknown as DragEvent;
}

describe('drag kind', () => {
	afterEach(() => {
		clearTaskDrag();
		clearSectionDrag();
	});

	it('recognises its own task drag even when the webview hides the custom type', () => {
		const start = dragEvent([]);
		setTaskDrag(start, 42);
		const over = dragEvent([]);
		expect(hasDragKind(over, 'task')).toBe(true);
		expect(hasDragKind(over, 'section')).toBe(false);
		expect(readDraggedTask(over)).toBe(42);
	});

	it('falls back to the plain text payload on drop', () => {
		const drop = dragEvent(['text/plain'], { 'text/plain': 'task:7' });
		expect(readDraggedTask(drop)).toBe(7);
	});

	it('carries a section through a webview that hides the custom type', () => {
		setSectionDrag(dragEvent([]), 3);
		const over = dragEvent([]);
		expect(hasDragKind(over, 'section')).toBe(true);
		expect(hasDragKind(over, 'task')).toBe(false);
		expect(readDraggedSection(over)).toBe(3);
	});

	it('rejects a plain text payload from another app', () => {
		const drop = dragEvent(['text/plain'], { 'text/plain': 'hello' });
		expect(hasDragKind(drop, 'task')).toBe(false);
		expect(readDraggedTask(drop)).toBeNull();
	});
});

// jsdom has no PointerEvent either: a mouse event with the pointer fields the
// module reads is enough to drive the gesture.
function pointerEvent(type: string, x: number, y: number, id = 1): PointerEvent {
	const e = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, button: 0 });
	Object.defineProperty(e, 'pointerId', { value: id });
	Object.defineProperty(e, 'pointerType', { value: 'mouse' });
	return e as unknown as PointerEvent;
}

describe('pointer drag', () => {
	afterEach(() => {
		cancelTouchDrag();
		// Let the click-suppression window from the finished drag expire.
		vi.advanceTimersByTime(200);
		document.body.innerHTML = '';
		vi.useRealTimers();
	});

	it('carries a row to the row under the pointer', () => {
		const calls: string[] = [];
		const off = setTouchTaskDragListener({
			begin: (id) => calls.push(`begin ${id}`),
			over: (id, mode) => calls.push(`over ${id}:${mode}`),
			drop: (id, mode) => calls.push(`drop ${id}:${mode}`)
		});
		const target = document.createElement('div');
		target.dataset.taskId = '2';
		document.body.appendChild(target);
		document.elementFromPoint = (x) => (x > 100 ? target : null);

		initPointerDrag(pointerEvent('pointerdown', 10, 10), 1);
		window.dispatchEvent(pointerEvent('pointermove', 20, 20));
		window.dispatchEvent(pointerEvent('pointermove', 140, 140));
		window.dispatchEvent(pointerEvent('pointerup', 140, 140));

		expect(calls).toContain('begin 1');
		expect(calls).toContain('over 2:nest');
		expect(calls).toContain('drop 2:nest');
		expect(document.body.querySelector('.row')?.parentElement).toBeTruthy();
		off();
	});

	it('lets a plain click through when the pointer never moves', () => {
		let clicked = false;
		window.addEventListener('click', () => (clicked = true), { once: true });
		initPointerDrag(pointerEvent('pointerdown', 10, 10), 1);
		window.dispatchEvent(pointerEvent('pointerup', 10, 10));
		window.dispatchEvent(new MouseEvent('click', { bubbles: true }));
		expect(clicked).toBe(true);
	});
});

describe('touch drag', () => {
	it('blocks scrolling while armed and releases it on touchend', () => {
		armDragOn(row);
		expect(scrollBlocked()).toBe(true);
		expect(ghosts()).toBe(1);
		updateTouchDrag(touchEvent('touchmove', 20, 40));
		endTouchDrag(touchEvent('touchend', 20, 40));
		expect(scrollBlocked()).toBe(false);
		expect(ghosts()).toBe(0);
		expect(row.style.opacity).toBe('');
	});

	it('releases scrolling when the touch is cancelled by the system', () => {
		armDragOn(row);
		window.dispatchEvent(touchEvent('touchcancel', 0, 0, 0));
		expect(scrollBlocked()).toBe(false);
		expect(ghosts()).toBe(0);
	});

	it('recovers on the next touch when the touchend was lost', () => {
		armDragOn(row);
		// touchend went to a detached row and never reached any handler.
		window.dispatchEvent(touchEvent('touchstart', 5, 5));
		expect(scrollBlocked()).toBe(false);
		expect(ghosts()).toBe(0);
		// And a fresh drag can start again.
		armDragOn(row);
		expect(scrollBlocked()).toBe(true);
	});

	it('releases scrolling when the app goes to the background', () => {
		armDragOn(row);
		Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true });
		document.dispatchEvent(new Event('visibilitychange'));
		Object.defineProperty(document, 'visibilityState', { value: 'visible', configurable: true });
		expect(scrollBlocked()).toBe(false);
	});
});

describe('touch drag between the phases of a day', () => {
	function phase(part: string): HTMLElement {
		const el = document.createElement('section');
		el.dataset.dayPartDrop = part;
		const inner = document.createElement('span');
		el.appendChild(inner);
		document.body.appendChild(el);
		return inner;
	}

	function listen() {
		const calls: string[] = [];
		const off = setTouchDayPartDragListener({
			begin: (id) => calls.push(`begin ${id}`),
			over: (part) => calls.push(`over ${part}`),
			drop: (part) => calls.push(`drop ${part}`)
		});
		return { calls, off };
	}

	it('reports the phase under the finger and the one it was let go over', () => {
		const evening = phase('evening');
		const begin = vi.fn();
		const over = vi.fn();
		const drop = vi.fn();
		const off = setTouchDayPartDragListener({ begin, over, drop });
		armDragOn(row);
		document.elementFromPoint = () => evening;
		updateTouchDrag(touchEvent('touchmove', 20, 40));
		expect(evening.parentElement!.classList.contains('touch-drag-over')).toBe(true);
		const result = endTouchDrag(touchEvent('touchend', 20, 40));
		expect(result).toBeNull();
		expect(begin).toHaveBeenCalledWith(1, { x: 10, y: 10 });
		expect(over).toHaveBeenCalledWith('evening', { x: 20, y: 40 });
		expect(drop).toHaveBeenCalledWith('evening');
		off();
	});

	it('drops over nothing when let go outside every phase', () => {
		const { calls, off } = listen();
		armDragOn(row);
		updateTouchDrag(touchEvent('touchmove', 20, 40));
		endTouchDrag(touchEvent('touchend', 20, 40));
		expect(calls).toEqual(['begin 1', 'over null', 'drop null']);
		off();
	});

	it('drops over nothing when the system cancels the touch', () => {
		const { calls, off } = listen();
		armDragOn(row);
		window.dispatchEvent(touchEvent('touchcancel', 0, 0, 0));
		expect(calls).toEqual(['begin 1', 'drop null']);
		off();
	});
});
