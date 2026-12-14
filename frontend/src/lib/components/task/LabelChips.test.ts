import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { Label } from '$lib/api/types';
import LabelChips from './LabelChips.svelte';

function label(overrides: Partial<Label> = {}): Label {
	return {
		id: 1,
		name: 'home',
		color: 'blue',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-10-01T09:00:00.000Z',
		updatedAt: '2026-10-01T09:00:00.000Z',
		...overrides
	};
}

describe('LabelChips remove control', () => {
	it('keeps chips static without an onRemove callback', () => {
		render(LabelChips, { props: { labels: [label()] } });

		expect(screen.getByText('home')).toBeTruthy();
		expect(screen.queryByRole('button')).toBeNull();
	});

	it('reveals a remove control on hover and keyboard focus', () => {
		render(LabelChips, {
			props: { labels: [label(), label({ id: 2, name: 'work' })], onRemove: vi.fn() }
		});

		const buttons = screen.getAllByRole('button');
		expect(buttons).toHaveLength(2);
		for (const button of buttons) {
			expect(button.className).toContain('opacity-0');
			expect(button.className).toContain('group-hover/chip:opacity-100');
			expect(button.className).toContain('focus:opacity-100');
		}
		expect(screen.getByRole('button', { name: 'Remove tag home' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Remove tag work' })).toBeTruthy();
	});

	it('removes the label without letting the row handle the click or pointer press', async () => {
		const home = label();
		const onRemove = vi.fn();
		const rowClick = vi.fn();
		const rowPointerDown = vi.fn();
		document.body.addEventListener('click', rowClick);
		document.body.addEventListener('pointerdown', rowPointerDown);
		try {
			render(LabelChips, { props: { labels: [home], onRemove } });
			const button = screen.getByRole('button', { name: 'Remove tag home' });

			await fireEvent.pointerDown(button);
			await fireEvent.click(button);

			expect(onRemove).toHaveBeenCalledWith(home);
			expect(rowClick).not.toHaveBeenCalled();
			expect(rowPointerDown).not.toHaveBeenCalled();
		} finally {
			document.body.removeEventListener('click', rowClick);
			document.body.removeEventListener('pointerdown', rowPointerDown);
		}
	});
});
