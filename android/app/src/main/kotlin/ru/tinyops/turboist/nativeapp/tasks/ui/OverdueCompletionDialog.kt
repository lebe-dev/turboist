package ru.tinyops.turboist.nativeapp.tasks.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ru.tinyops.turboist.core.model.Task
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.tasks.CompletionDayLabel
import ru.tinyops.turboist.nativeapp.tasks.completionDayChoices
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

/**
 * Asks which day a task that had slipped was actually finished on.
 *
 * Ticking late work off today does not mean it was done today, and recording it
 * as done now would credit the wrong day with it. The two days that cover most
 * cases lead, and the day it was due is offered as well when it is neither.
 */
@Composable
fun OverdueCompletionDialog(
    task: Task,
    today: LocalDate,
    zone: ZoneId,
    onPick: (Long) -> Unit,
    onDismiss: () -> Unit,
) {
    val choices = remember(task.localId, today, zone) { completionDayChoices(task, today, zone, Instant.now()) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.task_completeOverdue_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = stringResource(R.string.task_completeOverdue_description),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                for (choice in choices) {
                    OutlinedButton(
                        onClick = { onPick(choice.at) },
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(completionDayLabel(choice.label))
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = {
            TextButton(onClick = onDismiss) { Text(stringResource(R.string.common_cancel)) }
        },
    )
}

/** The words for one choice, with the date spelled out where the day has a name of its own. */
@Composable
private fun completionDayLabel(label: CompletionDayLabel): String =
    when (label) {
        CompletionDayLabel.Today -> stringResource(R.string.task_completeOverdue_today)
        CompletionDayLabel.Yesterday -> stringResource(R.string.task_completeOverdue_yesterday)
        is CompletionDayLabel.DueDate ->
            stringResource(R.string.task_completeOverdue_onDueDate, mediumDateLabel(label.day))
    }
