import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { beforeEach, describe, expect, it } from 'vitest';
import { DB_NAME, legacyContext, offlineDbName, openOfflineDB } from './db';
import { enqueueOp } from './outbox';
import {
	forgetContext,
	otherContextsWithPending,
	readContextIndex,
	rememberContextCounts
} from './contextRegistry';

const ONE = { instance: 'https://one.example.com', userId: 1 };
const TWO = { instance: 'https://one.example.com', userId: 2 };
const OTHER_INSTANCE = { instance: 'https://two.example.com', userId: 1 };

function stubLocalStorage(): void {
	const data = new Map<string, string>();
	Object.defineProperty(window, 'localStorage', {
		configurable: true,
		value: {
			getItem: (key: string) => data.get(key) ?? null,
			setItem: (key: string, value: string) => {
				data.set(key, String(value));
			},
			removeItem: (key: string) => {
				data.delete(key);
			},
			clear: () => data.clear(),
			key: (index: number) => [...data.keys()][index] ?? null,
			get length() {
				return data.size;
			}
		}
	});
}

beforeEach(() => {
	globalThis.indexedDB = new IDBFactory();
	stubLocalStorage();
});

describe('offline context isolation', () => {
	it('keeps the legacy database name for web and iOS', () => {
		expect(offlineDbName(legacyContext('https://a.example.com'))).toBe(DB_NAME);
		expect(offlineDbName(legacyContext('https://b.example.com'))).toBe(DB_NAME);
	});

	it('derives a distinct database name per instance and user', () => {
		const names = [
			offlineDbName(ONE),
			offlineDbName(TWO),
			offlineDbName(OTHER_INSTANCE),
			offlineDbName({ instance: 'https://one.example.com', userId: null })
		];
		expect(new Set(names).size).toBe(names.length);
		expect(names[0]).toContain('u1');
		expect(names[1]).toContain('u2');
	});

	it('never merges or deletes queued work when the user or instance changes', async () => {
		const first = await openOfflineDB(ONE);
		await enqueueOp(first, { type: 'task.complete', payload: { taskId: 1 } });
		expect(await first.listOutbox()).toHaveLength(1);

		const secondUser = await openOfflineDB(TWO);
		expect(await secondUser.listOutbox()).toHaveLength(0);
		await enqueueOp(secondUser, { type: 'task.complete', payload: { taskId: 2 } });

		const secondInstance = await openOfflineDB(OTHER_INSTANCE);
		expect(await secondInstance.listOutbox()).toHaveLength(0);

		// Reopening the first account still has its own op, untouched.
		const firstAgain = await openOfflineDB(ONE);
		const ops = await firstAgain.listOutbox();
		expect(ops).toHaveLength(1);
		expect(ops[0].payload.taskId).toBe(1);
		// The second account kept its own op too.
		const secondAgain = await openOfflineDB(TWO);
		expect(await secondAgain.listOutbox()).toHaveLength(1);

		first.close();
		secondUser.close();
		secondInstance.close();
		firstAgain.close();
		secondAgain.close();
	});

	it('still drops the legacy database when its server changes', async () => {
		const a = await openOfflineDB('https://legacy-a.example.com');
		await enqueueOp(a, { type: 'task.complete', payload: { taskId: 1 } });
		a.close();

		const b = await openOfflineDB('https://legacy-b.example.com');
		expect(await b.listOutbox()).toHaveLength(0);
		b.close();
	});
});

describe('offline context registry', () => {
	it('remembers queue sizes per context and reports other waiting accounts', () => {
		rememberContextCounts(ONE, 2, 1);

		expect(readContextIndex()).toHaveLength(1);
		expect(otherContextsWithPending(TWO)).toEqual([
			expect.objectContaining({ instance: ONE.instance, userId: 1, pending: 2, failed: 1 })
		]);
		expect(otherContextsWithPending(ONE)).toHaveLength(0);

		rememberContextCounts(ONE, 0, 0);
		expect(otherContextsWithPending(TWO)).toHaveLength(0);
	});

	it('forgets a context after its queue is discarded', () => {
		rememberContextCounts(ONE, 3, 0);
		forgetContext(ONE);
		expect(readContextIndex()).toHaveLength(0);
	});
});
