package ru.tinyops.turboist.nativeapp.shell

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.BugReport
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.ui.theme.TurboistTheme

/**
 * The bug shortcut in the Today bar, or nothing while the capture surface does
 * not offer one.
 */
@Composable
internal fun TodayBugButton(action: (() -> Unit)?) {
    if (action == null) return
    FilledIconButton(
        onClick = action,
        colors =
            IconButtonDefaults.filledIconButtonColors(
                containerColor = TurboistTheme.accents.bugButton,
                contentColor = MaterialTheme.colorScheme.onPrimary,
            ),
        modifier = Modifier.testTag(TODAY_BUG_BUTTON_TAG),
    ) {
        Icon(
            imageVector = Icons.Filled.BugReport,
            contentDescription = stringResource(R.string.native_quickAdd_bugButton),
        )
    }
}
