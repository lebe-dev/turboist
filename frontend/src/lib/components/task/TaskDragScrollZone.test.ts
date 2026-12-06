import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import TaskDragScrollZone from './TaskDragScrollZone.svelte';

function renderZone(direction: 'up' | 'down' = 'down'): {
	zone: HTMLElement;
	main: HTMLElement;
	scrollBy: ReturnType<typeof vi.fn>;
} {
	const main = document.createElement('main');
	document.body.appendChild(main);
	const scrollBy = vi.fn();
	main.scrollBy = scrollBy;
	render(TaskDragScrollZone, { target: main, props: { direction } });
	return { zone: screen.getByRole('status'), main, scrollBy };
}

afterEach(() => {
	vi.restoreAllMocks();
});

it('keeps scrolling the task list while a desktop pointer remains over the bottom zone', async () => {
	let nextFrame: FrameRequestCallback | null = null;
	vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
		nextFrame = callback;
		return 1;
	});
	vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => undefined);
	const { zone, main, scrollBy } = renderZone();

	await fireEvent.pointerEnter(zone);
	expect(nextFrame).not.toBeNull();
	(nextFrame as unknown as FrameRequestCallback)(0);
	expect(scrollBy).toHaveBeenCalledWith({ top: 12 });

	await fireEvent.pointerLeave(zone);
	expect(window.cancelAnimationFrame).toHaveBeenCalledWith(1);
	main.remove();
});

it('scrolls the list up while the pointer remains over the top zone', async () => {
	let nextFrame: FrameRequestCallback | null = null;
	vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
		nextFrame = callback;
		return 1;
	});
	vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => undefined);
	const { zone, main, scrollBy } = renderZone('up');

	await fireEvent.pointerEnter(zone);
	(nextFrame as unknown as FrameRequestCallback)(0);
	expect(scrollBy).toHaveBeenCalledWith({ top: -12 });

	await fireEvent.pointerLeave(zone);
	expect(window.cancelAnimationFrame).toHaveBeenCalledWith(1);
	main.remove();
});

it('starts the same scrolling loop for browser drag events', async () => {
	const requestFrame = vi.spyOn(window, 'requestAnimationFrame').mockReturnValue(2);
	const { zone, main } = renderZone();

	const event = new MouseEvent('dragover', { bubbles: true, cancelable: true });
	zone.dispatchEvent(event);

	expect(event.defaultPrevented).toBe(true);
	expect(requestFrame).toHaveBeenCalledOnce();
	main.remove();
});
