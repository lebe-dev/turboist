import type { DayPart } from '$lib/api/types';
import { dropModeForOffset, type DropMode } from './dependencyDrop';
import type { DragPoint } from "./dayPartDropPosition";

export const SECTION_MIME = 'application/x-turboist-section';
export const TASK_MIME = 'application/x-turboist-task';

// Tracks the item currently being dragged with the mouse. `dataTransfer` does
// not expose the dragged id during `dragover` (only on `drop`), and a webview
// may hide the custom MIME type from `types` entirely. The module state keeps
// drop targets working there as well.
let draggingTaskId: number | null = null;
let draggingSectionId: number | null = null;

export function setSectionDrag(e: DragEvent, sectionId: number): void {
	draggingSectionId = sectionId;
	if (!e.dataTransfer) return;
	e.dataTransfer.setData(SECTION_MIME, String(sectionId));
	e.dataTransfer.setData('text/plain', `section:${sectionId}`);
	e.dataTransfer.effectAllowed = 'move';
}

export function clearSectionDrag(): void {
	draggingSectionId = null;
}

export function setTaskDrag(e: DragEvent, taskId: number): void {
	draggingTaskId = taskId;
	if (!e.dataTransfer) return;
	e.dataTransfer.setData(TASK_MIME, String(taskId));
	e.dataTransfer.setData('text/plain', `task:${taskId}`);
	e.dataTransfer.effectAllowed = 'move';
}

export function currentDraggingTaskId(): number | null {
	return draggingTaskId;
}

export function clearTaskDrag(): void {
	draggingTaskId = null;
}

const PLAIN_PREFIX: Record<'section' | 'task', string> = {
	section: 'section:',
	task: 'task:'
};

/**
 * Reads an id from the custom MIME type when the webview preserves it, and
 * falls back to the plain text payload otherwise. The plain payload is only
 * readable on drop, which is enough for the write itself.
 */
function readId(e: DragEvent, kind: 'section' | 'task'): number | null {
	if (!e.dataTransfer) return null;
	const mime = kind === 'section' ? SECTION_MIME : TASK_MIME;
	const fromMime = e.dataTransfer.getData(mime);
	const prefix = PLAIN_PREFIX[kind];
	const raw = fromMime !== '' ? fromMime : e.dataTransfer.getData('text/plain');
	const id = Number(raw.startsWith(prefix) ? raw.slice(prefix.length) : raw);
	return Number.isFinite(id) && id > 0 ? id : null;
}

export function hasDragKind(e: DragEvent, kind: 'section' | 'task'): boolean {
	if (!e.dataTransfer) return false;
	const fromModule = kind === 'task' ? draggingTaskId : draggingSectionId;
	if (fromModule !== null) return true;
	const mime = kind === 'section' ? SECTION_MIME : TASK_MIME;
	return Array.from(e.dataTransfer.types).includes(mime);
}

export function readDraggedSection(e: DragEvent): number | null {
	return draggingSectionId ?? readId(e, 'section');
}

export function readDraggedTask(e: DragEvent): number | null {
	return draggingTaskId ?? readId(e, 'task');
}

// Returns true if the cursor is in the upper half of the rect.
export function isUpperHalf(e: DragEvent, rect: DOMRect): boolean {
	return e.clientY < rect.top + rect.height / 2;
}

// --- Touch drag-and-drop for mobile ---

interface TouchDragState {
	taskId: number;
	ghostEl: HTMLElement | null;
	sourceEl: HTMLElement | null;
	startX: number;
	startY: number;
	started: boolean;
	armed: boolean;
	holdTimer: ReturnType<typeof setTimeout> | null;
}

let activeTouchDrag: TouchDragState | null = null;

/** The active page observes row drops for dependencies and nesting. */
export interface TouchTaskDragListener {
	begin(taskId: number): void;
	over(targetId: number | null, mode: DropMode | null, x: number, y: number): void;
	drop(targetId: number | null, mode: DropMode | null): void;
	detach?(taskId: number): void;
}

let touchTaskListener: TouchTaskDragListener | null = null;

/**
 * The Today page observes a carried row for the phase of the day under the
 * finger. Phases are marked with `data-day-part-drop`: the section of each
 * phase and every phase of the drop bar floating over the list.
 */
export interface TouchDayPartDragListener {
	begin(taskId: number, point: DragPoint): void;
	over(part: DayPart | null, point: DragPoint): void;
	drop(part: DayPart | null): void;
}

let touchDayPartListener: TouchDayPartDragListener | null = null;

export function setTouchDayPartDragListener(listener: TouchDayPartDragListener): () => void {
	touchDayPartListener = listener;
	return () => {
		if (touchDayPartListener === listener) touchDayPartListener = null;
	};
}

const DAY_PARTS: readonly DayPart[] = ['morning', 'afternoon', 'evening', 'none'];

function dayPartAt(el: Element | null): DayPart | null {
	const raw = el?.closest('[data-day-part-drop]')?.getAttribute('data-day-part-drop');
	return DAY_PARTS.find((p) => p === raw) ?? null;
}

export function setTouchTaskDragListener(listener: TouchTaskDragListener): () => void {
	touchTaskListener = listener;
	return () => {
		if (touchTaskListener === listener) touchTaskListener = null;
	};
}

function taskIdAt(el: Element | null): number | null {
	const raw = el?.closest('[data-task-id]')?.getAttribute('data-task-id');
	const id = Number(raw);
	return raw && Number.isFinite(id) ? id : null;
}

// Finds the task row under the finger and where inside its height the finger
// sits, so the touch path can offer the same dependency/nest split the mouse
// path computes from `getBoundingClientRect` on the row's own dragover.
function taskRowHitAt(el: Element | null, clientY: number): { targetId: number; mode: DropMode } | null {
	const rowEl = el?.closest('[data-task-id]') ?? null;
	const targetId = taskIdAt(rowEl);
	if (!rowEl || targetId === null) return null;
	const rect = rowEl.getBoundingClientRect();
	const relativeY = rect.height > 0 ? (clientY - rect.top) / rect.height : 0.5;
	return { targetId, mode: dropModeForOffset(relativeY) };
}

// Svelte registers touchmove handlers as passive, so the preventDefault in
// updateTouchDrag cannot stop the page from scrolling under an armed drag. A
// non-passive window listener, held only while a drag is armed, can.
function blockScroll(e: TouchEvent): void {
	if (e.cancelable) e.preventDefault();
}
let highlightedSectionEl: Element | null = null;
const SCROLL_CANCEL_THRESHOLD = 10; // px finger movement before long-press fires → cancel drag, allow scroll
const HOLD_DURATION_MS = 350; // long-press duration before drag is armed

function clearHighlight() {
	if (highlightedSectionEl) {
		(highlightedSectionEl as HTMLElement).dataset.touchDragOver = '';
		delete (highlightedSectionEl as HTMLElement).dataset.touchDragOver;
		highlightedSectionEl.classList.remove('touch-drag-over');
		highlightedSectionEl = null;
	}
}

function createGhost(taskId: number): { ghostEl: HTMLElement; sourceEl: HTMLElement } | null {
	const sourceEl = document.querySelector(`[data-task-id="${taskId}"]`) as HTMLElement | null;
	if (!sourceEl) return null;
	const ghost = sourceEl.cloneNode(true) as HTMLElement;
	// Keep the ghost out of `[data-task-id]` lookups and hit-testing.
	ghost.removeAttribute('data-task-id');
	const rect = sourceEl.getBoundingClientRect();
	ghost.style.cssText = `
		position: fixed;
		left: ${rect.left}px;
		top: ${rect.top}px;
		width: ${rect.width}px;
		opacity: 0.8;
		pointer-events: none;
		z-index: 9999;
		border-radius: 8px;
		box-shadow: 0 8px 24px rgba(0,0,0,0.18);
		transform: scale(1.02);
		transition: none;
	`;
	document.body.appendChild(ghost);
	sourceEl.style.opacity = '0.3';
	return { ghostEl: ghost, sourceEl };
}

function moveGhost(ghostEl: HTMLElement, x: number, y: number): void {
	ghostEl.style.left = `${x - ghostEl.offsetWidth / 2}px`;
	ghostEl.style.top = `${y - 30}px`;
}

function trackDropTarget(clientX: number, clientY: number, ghostEl: HTMLElement): void {
	ghostEl.style.display = 'none';
	const el = document.elementFromPoint(clientX, clientY);
	ghostEl.style.display = '';

	clearHighlight();
	const sectionEl = el?.closest('[data-task-detach]') ??
		(touchDayPartListener ? el?.closest('[data-day-part-drop]') : null) ??
		(!taskRowHitAt(el, clientY) || !touchTaskListener
			? el?.closest('[data-section-id]') ?? el?.closest('[data-section-root]')
			: null);
	if (sectionEl && sectionEl !== highlightedSectionEl) {
		sectionEl.classList.add('touch-drag-over');
		highlightedSectionEl = sectionEl;
	}
	const hit = taskRowHitAt(el, clientY);
	touchTaskListener?.over(hit?.targetId ?? null, hit?.mode ?? null, clientX, clientY);
	touchDayPartListener?.over(dayPartAt(el), { x: clientX, y: clientY });
}

// Resolves what is under the pointer when the gesture ends. Row drops are
// committed through the task listener; a section or the project root is
// returned for the page to move the task there.
function dropAt(
	taskId: number,
	clientX: number,
	clientY: number
): { taskId: number; sectionId: number | null } | null {
	const el = document.elementFromPoint(clientX, clientY);
	if (touchDayPartListener) {
		touchDayPartListener.drop(dayPartAt(el));
		return null;
	}
	const hit = taskRowHitAt(el, clientY);
	touchTaskListener?.drop(hit?.targetId ?? null, hit?.mode ?? null);
	if (hit && touchTaskListener) return null;
	if (el?.closest('[data-task-detach]')) {
		touchTaskListener?.detach?.(taskId);
		return null;
	}
	const sectionEl = el?.closest('[data-section-id]');
	if (sectionEl) {
		const rawId = sectionEl.getAttribute('data-section-id');
		return { taskId, sectionId: rawId !== null ? Number(rawId) : null };
	}
	if (el?.closest('[data-section-root]')) return { taskId, sectionId: null };
	return null;
}

function armDrag(): void {
	const state = activeTouchDrag;
	if (!state) return;
	state.armed = true;
	state.holdTimer = null;
	if (typeof navigator !== 'undefined' && typeof navigator.vibrate === 'function') {
		try { navigator.vibrate(15); } catch { /* noop */ }
	}

	const visual = createGhost(state.taskId);
	if (!visual) { activeTouchDrag = null; return; }
	state.ghostEl = visual.ghostEl;
	state.sourceEl = visual.sourceEl;
	state.started = true;
	window.addEventListener('touchmove', blockScroll, { passive: false });
	touchTaskListener?.begin(state.taskId);
	touchDayPartListener?.begin(state.taskId, { x: state.startX, y: state.startY });
}

// Undoes everything a touch drag may have set up: hold timer, ghost, faded
// source row, section highlight and — crucially — the window-level scroll
// blocker. Safe to call at any phase and more than once.
function teardownTouchDrag(): TouchDragState | null {
	const state = activeTouchDrag;
	if (!state) return null;
	activeTouchDrag = null;
	if (state.holdTimer !== null) clearTimeout(state.holdTimer);
	window.removeEventListener('touchmove', blockScroll);
	if (state.ghostEl?.parentNode) state.ghostEl.parentNode.removeChild(state.ghostEl);
	if (state.sourceEl) state.sourceEl.style.opacity = '';
	clearHighlight();
	return state;
}

// Aborts a drag without dropping anything (touchcancel, app backgrounded,
// stale gesture). Lets the page drop its own drag highlight too.
export function cancelTouchDrag(): void {
	const state = teardownTouchDrag();
	if (!state?.started) return;
	touchTaskListener?.drop(null, null);
	touchDayPartListener?.drop(null);
}

// The row's own touchend/touchcancel handlers are not enough on their own:
// Android browsers send touchcancel when a system gesture or the
// long-press itself steals the touch, and when the row re-renders mid-drag
// (SSE update, list reorder) the remaining events go to the detached node and
// never reach any handler. Either way the armed drag used to stay alive — the
// ghost hung on screen and the window touchmove blocker killed scrolling
// until the app was restarted. These window listeners guarantee cleanup.
let safetyNetInstalled = false;
function installDragSafetyNet(): void {
	if (safetyNetInstalled || typeof window === 'undefined') return;
	safetyNetInstalled = true;
	// Capture phase runs before the row's touchstart, so a stale drag left by
	// a lost touchend is cleared before a new one is initialised.
	window.addEventListener(
		'touchstart',
		(e) => {
			if (activeTouchDrag && e.touches.length === 1) cancelTouchDrag();
		},
		{ capture: true, passive: true }
	);
	window.addEventListener('touchcancel', () => cancelTouchDrag(), { capture: true, passive: true });
	window.addEventListener('blur', () => {
		cancelTouchDrag();
		finishPointerDrag(0, 0, true);
	});
	document.addEventListener('visibilitychange', () => {
		if (document.visibilityState === 'hidden') {
			cancelTouchDrag();
			finishPointerDrag(0, 0, true);
		}
	});
}

export function initTouchDrag(e: TouchEvent, taskId: number, _sourceEl: HTMLElement): void {
	installDragSafetyNet();
	if (activeTouchDrag) return;
	const touch = e.touches[0];
	const state: TouchDragState = {
		taskId,
		ghostEl: null,
		sourceEl: null,
		startX: touch.clientX,
		startY: touch.clientY,
		started: false,
		armed: false,
		holdTimer: null
	};
	activeTouchDrag = state;
	state.holdTimer = setTimeout(armDrag, HOLD_DURATION_MS);
}

export function updateTouchDrag(e: TouchEvent): boolean {
	if (!activeTouchDrag) return false;
	const touch = e.touches[0];
	const dx = touch.clientX - activeTouchDrag.startX;
	const dy = touch.clientY - activeTouchDrag.startY;

	if (!activeTouchDrag.armed) {
		// Before long-press fires: any meaningful finger movement = user wants to scroll, abort drag entirely.
		if (Math.sqrt(dx * dx + dy * dy) >= SCROLL_CANCEL_THRESHOLD) {
			cancelTouchDrag();
		}
		return false;
	}

	if (!activeTouchDrag.started || !activeTouchDrag.ghostEl) return false;

	e.preventDefault();
	moveGhost(activeTouchDrag.ghostEl, touch.clientX, touch.clientY);
	trackDropTarget(touch.clientX, touch.clientY, activeTouchDrag.ghostEl);

	return true;
}

export function endTouchDrag(e: TouchEvent): { taskId: number; sectionId: number | null } | null {
	const state = teardownTouchDrag();
	if (!state?.started) return null;

	// Find drop target
	const touch = e.changedTouches[0];
	if (!touch) {
		touchTaskListener?.drop(null, null);
		touchDayPartListener?.drop(null);
		return null;
	}
	return dropAt(state.taskId, touch.clientX, touch.clientY);
}

// --- Pointer drag-and-drop for desktop ---

// WKWebView can swallow the HTML5 drag events, so the desktop shell drives the
// same long-press/drop machinery from pointer events. Native drag stays off
// there (the row renders as not draggable), while the web keeps HTML5 DnD.
interface PointerDragState {
	taskId: number;
	startX: number;
	startY: number;
	pointerId: number;
	ghostEl: HTMLElement | null;
	sourceEl: HTMLElement | null;
	started: boolean;
}

let activePointerDrag: PointerDragState | null = null;
const POINTER_DRAG_THRESHOLD = 5;
let suppressClickTimer: ReturnType<typeof setTimeout> | null = null;
let bodyUserSelect = '';

function suppressNextClick(): void {
	const handler = (ev: MouseEvent) => {
		ev.preventDefault();
		ev.stopPropagation();
	};
	window.addEventListener('click', handler, { capture: true, once: true });
	if (suppressClickTimer !== null) clearTimeout(suppressClickTimer);
	suppressClickTimer = setTimeout(() => {
		window.removeEventListener('click', handler, true);
		suppressClickTimer = null;
	}, 100);
}

function detachPointerListeners(): void {
	window.removeEventListener('pointermove', onPointerDragMove);
	window.removeEventListener('pointerup', onPointerDragEnd);
	window.removeEventListener('pointercancel', onPointerDragCancel);
	window.removeEventListener('dragstart', onPointerNativeDragStart, true);
}

function finishPointerDrag(clientX: number, clientY: number, cancelled: boolean): void {
	const state = activePointerDrag;
	if (!state) return;
	activePointerDrag = null;
	detachPointerListeners();
	if (state.ghostEl?.parentNode) state.ghostEl.parentNode.removeChild(state.ghostEl);
	if (state.sourceEl) state.sourceEl.style.opacity = '';
	document.body.style.userSelect = bodyUserSelect;
	clearHighlight();
	if (!state.started) return;
	suppressNextClick();
	if (cancelled) {
		touchTaskListener?.drop(null, null);
		touchDayPartListener?.drop(null);
		return;
	}
	const result = dropAt(state.taskId, clientX, clientY);
	if (result) window.dispatchEvent(new CustomEvent('turboist:task-touch-drop', { detail: result }));
}

function onPointerDragMove(e: PointerEvent): void {
	const state = activePointerDrag;
	if (!state || e.pointerId !== state.pointerId) return;
	if (!state.started) {
		const dx = e.clientX - state.startX;
		const dy = e.clientY - state.startY;
		if (Math.sqrt(dx * dx + dy * dy) < POINTER_DRAG_THRESHOLD) return;
		const visual = createGhost(state.taskId);
		if (!visual) {
			finishPointerDrag(e.clientX, e.clientY, true);
			return;
		}
		state.ghostEl = visual.ghostEl;
		state.sourceEl = visual.sourceEl;
		state.started = true;
		document.getSelection()?.removeAllRanges();
		bodyUserSelect = document.body.style.userSelect;
		document.body.style.userSelect = 'none';
		touchTaskListener?.begin(state.taskId);
		touchDayPartListener?.begin(state.taskId, { x: state.startX, y: state.startY });
	}
	if (!state.ghostEl) return;
	e.preventDefault();
	moveGhost(state.ghostEl, e.clientX, e.clientY);
	trackDropTarget(e.clientX, e.clientY, state.ghostEl);
}

function onPointerDragEnd(e: PointerEvent): void {
	const state = activePointerDrag;
	if (!state || e.pointerId !== state.pointerId) return;
	finishPointerDrag(e.clientX, e.clientY, false);
}

function onPointerDragCancel(): void {
	finishPointerDrag(0, 0, true);
}

function onPointerNativeDragStart(): void {
	finishPointerDrag(0, 0, true);
}

export function initPointerDrag(e: PointerEvent, taskId: number): void {
	if (e.button !== 0 || e.pointerType === 'touch') return;
	if (activeTouchDrag || activePointerDrag) return;
	installDragSafetyNet();
	activePointerDrag = {
		taskId,
		startX: e.clientX,
		startY: e.clientY,
		pointerId: e.pointerId,
		ghostEl: null,
		sourceEl: null,
		started: false
	};
	window.addEventListener('pointermove', onPointerDragMove, { passive: false });
	window.addEventListener('pointerup', onPointerDragEnd);
	window.addEventListener('pointercancel', onPointerDragCancel);
	// A real native drag takes over the gesture; leave it to the browser.
	window.addEventListener('dragstart', onPointerNativeDragStart, true);
}
