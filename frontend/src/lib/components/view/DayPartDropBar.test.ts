import { act, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { useDayPartDrag } from '$lib/hooks/useDayPartDrag.svelte';
import DayPartDropBar from './DayPartDropBar.svelte';

afterEach(() => {
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
});

it('follows a moving drag and remains reachable for a drop', async () => {
	vi.stubGlobal('ResizeObserver', class {
		observe() {}
		unobserve() {}
		disconnect() {}
	});
	vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(360);
	vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(90);
	const onMove = vi.fn();
	const drag = useDayPartDrag({ originOf: () => 'morning', onMove });
	drag.begin(7, { x: 500, y: 430 });
	render(DayPartDropBar, {
		props: { drag, parts: [{ part: 'evening', label: 'Evening', interval: null }] }
	});
	const bar = screen.getByTestId('day-part-drop-bar');
	await waitFor(() => expect(bar.style.top).toBe('324px'));

	// A dragover outside the picker still reaches its window listener.
	await act(() => {
		document.body.dispatchEvent(new MouseEvent('dragover', { bubbles: true, clientX: 500, clientY: 570 }));
	});
	expect(bar.style.top).toBe('464px');

	const target = screen.getByRole('region', { name: 'Evening' });
	await act(() => {
		target.dispatchEvent(new MouseEvent('dragover', { bubbles: true, cancelable: true, clientX: 500, clientY: 540 }));
	});
	expect(bar.style.top).toBe('464px');
	expect(drag.landing).toBe('evening');
	await fireEvent.drop(target);
	expect(onMove).toHaveBeenCalledWith(7, 'evening');
});
