package ru.tinyops.turboist.nativeapp.projects.ui

import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.tasks.ui.SubtaskDragState

@Composable
internal fun ProjectDragScrollZone(
    drag: SubtaskDragState,
    listState: LazyListState,
    modifier: Modifier = Modifier,
) {
    val step = with(LocalDensity.current) { 12.dp.toPx() }
    DisposableEffect(drag) { onDispose { drag.placeScrollDownZone(null) } }
    LaunchedEffect(drag.scrollDownActive, listState, step) {
        while (drag.scrollDownActive) {
            listState.scrollBy(step)
            withFrameNanos { }
        }
    }
    Surface(
        modifier =
            modifier
                .fillMaxWidth()
                .onGloballyPositioned { drag.placeScrollDownZone(it.boundsInRoot()) },
        shape = MaterialTheme.shapes.large,
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        tonalElevation = 4.dp,
        shadowElevation = 4.dp,
    ) {
        Text(
            text = stringResource(R.string.native_project_dragScrollDown),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 18.dp),
        )
    }
}
