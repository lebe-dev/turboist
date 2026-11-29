import { render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const platform = vi.hoisted(() => ({ backup: true }));

vi.mock('$lib/native/platform', async (importOriginal) => {
	const actual = await importOriginal<typeof import('$lib/native/platform')>();
	return {
		...actual,
		isBackupAvailable: () => platform.backup
	};
});

import BackupRestoreSection from './BackupRestoreSection.svelte';

beforeEach(() => {
	platform.backup = true;
});

describe('BackupRestoreSection platform gating', () => {
	it('shows the export and restore controls on web and iOS', () => {
		render(BackupRestoreSection);
		expect(screen.getByText('Download backup')).toBeInTheDocument();
		expect(screen.getByText('Choose backup file…')).toBeInTheDocument();
		expect(screen.getByText('Restore from file')).toBeInTheDocument();
		expect(screen.queryByTestId('backup-desktop-note')).not.toBeInTheDocument();
	});

	it('hides the controls and explains why on desktop', () => {
		platform.backup = false;
		render(BackupRestoreSection);

		expect(screen.queryByText('Download backup')).not.toBeInTheDocument();
		expect(screen.queryByText('Choose backup file…')).not.toBeInTheDocument();
		expect(screen.queryByText('Restore from file')).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Restore' })).not.toBeInTheDocument();
		expect(screen.getByTestId('backup-desktop-note')).toHaveTextContent(
			'not available in the desktop app'
		);
	});

	it('keeps the section heading and description on desktop', () => {
		platform.backup = false;
		render(BackupRestoreSection);
		expect(screen.getByRole('heading', { name: 'Backup & Restore' })).toBeInTheDocument();
		expect(
			screen.getByText(
				'Download a snapshot of your data or restore it from a previously saved file.'
			)
		).toBeInTheDocument();
	});
});
