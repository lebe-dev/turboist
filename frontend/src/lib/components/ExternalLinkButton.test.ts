import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ExternalLinkButton from './ExternalLinkButton.svelte';

describe('ExternalLinkButton', () => {
	it('opens the link in a new tab', () => {
		render(ExternalLinkButton, {
			link: { href: 'https://example.com/docs', text: 'Docs', label: 'Docs' }
		});

		const link = screen.getByRole('link', { name: 'Docs' });
		expect(link).toHaveAttribute('href', 'https://example.com/docs');
		expect(link).toHaveAttribute('target', '_blank');
		expect(link).toHaveAttribute('rel', 'noopener noreferrer');
	});
});
