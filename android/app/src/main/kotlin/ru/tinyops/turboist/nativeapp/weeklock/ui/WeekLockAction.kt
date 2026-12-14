package ru.tinyops.turboist.nativeapp.weeklock.ui

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TooltipAnchorPosition
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.launch
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.weeklock.WeekLockMessage
import ru.tinyops.turboist.nativeapp.weeklock.WeekLockViewModel

/** Tags the lock control in the Planning screen's top bar. */
const val WEEK_LOCK_BUTTON_TAG: String = "week-lock-button"

/** Tags the button that confirms turning the lock on. */
const val WEEK_LOCK_CONFIRM_TAG: String = "week-lock-confirm"

/** The Week lock control, wired to the replica. Hidden when disabled and inactive. */
@Composable
fun WeekLockControl(viewModel: WeekLockViewModel = hiltViewModel()) {
    val presenter = viewModel.presenter
    val enabled by presenter.enabled.collectAsStateWithLifecycle()
    val active by presenter.active.collectAsStateWithLifecycle()
    if (!enabled && !active) return
    WeekLockAction(active = active, onLock = presenter::lock, messages = presenter.messages)
}

/**
 * The weekly focus lock, in the Planning screen's top bar.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WeekLockAction(
    active: Boolean,
    onLock: () -> Unit,
    modifier: Modifier = Modifier,
    messages: Flow<WeekLockMessage> = emptyFlow(),
) {
    var confirming by remember { mutableStateOf(false) }
    var announcement by remember { mutableStateOf<String?>(null) }
    val tooltip = rememberTooltipState(isPersistent = true)
    val scope = rememberCoroutineScope()
    val explanation =
        stringResource(if (active) R.string.native_weekLock_activeTooltip else R.string.native_weekLock_tooltip)
    val label = stringResource(if (active) R.string.native_weekLock_activeTooltip else R.string.native_weekLock_button)
    val locked = stringResource(R.string.native_weekLock_locked)
    val failed = stringResource(R.string.native_weekLock_failed)

    LaunchedEffect(messages, locked, failed) {
        messages.collect { message ->
            announcement =
                when (message) {
                    WeekLockMessage.LOCKED -> locked
                    WeekLockMessage.FAILED -> failed
                }
            tooltip.show()
        }
    }
    LaunchedEffect(tooltip.isVisible) { if (!tooltip.isVisible) announcement = null }

    TooltipBox(
        positionProvider = TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Below),
        tooltip = { PlainTooltip { Text(announcement ?: explanation) } },
        state = tooltip,
        modifier = modifier,
    ) {
        IconButton(
            onClick = {
                if (active) {
                    scope.launch { tooltip.show() }
                } else {
                    confirming = true
                }
            },
            modifier = Modifier.testTag(WEEK_LOCK_BUTTON_TAG),
        ) {
            Icon(
                imageVector = if (active) Icons.Filled.Lock else Icons.Outlined.LockOpen,
                contentDescription = label,
                tint = if (active) MaterialTheme.colorScheme.primary else LocalContentColor.current,
            )
        }
    }

    if (confirming) {
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text(stringResource(R.string.native_weekLock_confirmTitle)) },
            text = { Text(stringResource(R.string.native_weekLock_confirmDescription)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirming = false
                        onLock()
                    },
                    modifier = Modifier.testTag(WEEK_LOCK_CONFIRM_TAG),
                ) {
                    Text(stringResource(R.string.native_weekLock_confirm))
                }
            },
            dismissButton = {
                TextButton(onClick = { confirming = false }) { Text(stringResource(R.string.common_cancel)) }
            },
        )
    }
}
