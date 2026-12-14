package ru.tinyops.turboist.nativeapp.weeklock.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.weeklock.WeekLockViewModel

/**
 * Whether the weekly focus lock runs right now.
 * Off unless a screen provides it, keeping previews and tests free of the replica.
 */
@Suppress("CompositionLocalAllowlist")
val LocalWeekLockActive = compositionLocalOf { false }

/** Provides [LocalWeekLockActive] from the replica to everything inside [content]. */
@Composable
fun ProvideWeekLockActive(
    viewModel: WeekLockViewModel = hiltViewModel(),
    content: @Composable () -> Unit,
) {
    val active by viewModel.presenter.active.collectAsStateWithLifecycle()
    CompositionLocalProvider(LocalWeekLockActive provides active, content = content)
}

/** Concise banner shown on Week and Planning screens while the weekly lock is active. */
@Composable
fun WeekLockBanner(modifier: Modifier = Modifier) {
    if (!LocalWeekLockActive.current) return
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.tertiaryContainer,
        contentColor = MaterialTheme.colorScheme.onTertiaryContainer,
        modifier = modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(Icons.Outlined.Lock, contentDescription = null, modifier = Modifier.size(16.dp))
            Text(
                text = stringResource(R.string.native_weekLock_banner),
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

/** The line a project picker shows while the weekly lock runs; nothing otherwise. */
@Composable
fun WeekLockMoveHint(modifier: Modifier = Modifier) {
    if (!LocalWeekLockActive.current) return
    Text(
        text = stringResource(R.string.native_weekLock_moveHint),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier.padding(horizontal = 24.dp, vertical = 4.dp),
    )
}
