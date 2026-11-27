export interface DragPoint {
	x: number;
	y: number;
}

interface Size {
	width: number;
	height: number;
}

const EDGE = 8;
const GAP = 16;

export function positionDayPartDropBar(
	pointer: DragPoint,
	bar: Size,
	viewport: Size,
	previous: DragPoint | null
): DragPoint {
	const maxX = Math.max(EDGE, viewport.width - bar.width - EDGE);
	const maxY = Math.max(EDGE, viewport.height - bar.height - EDGE);
	// Leave a corridor into the bar. If it followed every pixel, its targets
	// would move away every time the pointer tried to cross the gap.
	if (
		previous && previous.x <= maxX && previous.y <= maxY &&
		pointer.x >= previous.x && pointer.x <= previous.x + bar.width &&
		pointer.y >= previous.y - GAP && pointer.y <= previous.y + bar.height + GAP
	) return previous;

	const above = pointer.y - GAP - bar.height;
	return {
		x: Math.max(EDGE, Math.min(maxX, pointer.x - bar.width / 2)),
		y: Math.max(EDGE, Math.min(maxY, above >= EDGE ? above : pointer.y + GAP))
	};
}
