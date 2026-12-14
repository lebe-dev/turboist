package ru.tinyops.turboist.nativeapp.projects.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.SelectableDates
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import ru.tinyops.turboist.nativeapp.R
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.time.temporal.TemporalAdjusters

private const val PRESET_DAYS_WEEK = 7L
private const val PRESET_DAYS_FORTNIGHT = 14L
private const val PRESET_DAYS_MONTH = 30L

/**
 * Confirmation dialog for activating or extending an irreversible project work lock.
 *
 * Offers quick presets (End of week, 7 days, 14 days, 30 days) and a custom date
 * picker capped at one calendar month from [today]. When [currentLockDate] is set,
 * only dates strictly after it are selectable so an active lock cannot be shortened.
 */
@Composable
fun ProjectLockDialog(
    projectTitle: String,
    today: LocalDate,
    currentLockDate: LocalDate?,
    onConfirm: (LocalDate) -> Unit,
    onDismiss: () -> Unit,
) {
    val maxDate = remember(today) { today.plusMonths(1) }
    val minDate = remember(today, currentLockDate) { (currentLockDate ?: today).plusDays(1) }
    val canSelectAny = !minDate.isAfter(maxDate)
    val presets = remember(today, maxDate) { lockPresets(today, maxDate) }
    val defaultDate =
        remember(presets, minDate, maxDate, canSelectAny) {
            defaultLockDate(presets, minDate, maxDate, canSelectAny)
        }
    var selectedDate by remember(defaultDate) { mutableStateOf(defaultDate) }
    var showDatePicker by remember { mutableStateOf(false) }

    val extending = currentLockDate != null
    val validSelection = selectedDate?.takeIf { isInRange(it, minDate, maxDate) }
    val titleRes =
        if (extending) R.string.native_projectLock_extendTitle else R.string.native_projectLock_dialogTitle
    val confirmRes =
        if (extending) R.string.native_projectLock_confirmExtend else R.string.native_projectLock_confirm

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(titleRes)) },
        text = {
            ProjectLockDialogBody(
                projectTitle = projectTitle,
                canSelectAny = canSelectAny,
                presets = presets,
                minDate = minDate,
                maxDate = maxDate,
                selectedDate = selectedDate,
                validSelection = validSelection,
                onSelectPreset = { selectedDate = it },
                onOpenPicker = { showDatePicker = true },
            )
        },
        confirmButton = {
            TextButton(
                enabled = validSelection != null,
                onClick = {
                    if (validSelection != null) {
                        onConfirm(validSelection)
                        onDismiss()
                    }
                },
            ) { Text(stringResource(confirmRes)) }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text(stringResource(R.string.common_cancel)) }
        },
    )

    if (showDatePicker && canSelectAny) {
        ProjectLockDatePickerDialog(
            initialDate = validSelection ?: minDate,
            minDate = minDate,
            maxDate = maxDate,
            onPick = { picked ->
                selectedDate = picked
                showDatePicker = false
            },
            onDismiss = { showDatePicker = false },
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ProjectLockDialogBody(
    projectTitle: String,
    canSelectAny: Boolean,
    presets: List<LockPreset>,
    minDate: LocalDate,
    maxDate: LocalDate,
    selectedDate: LocalDate?,
    validSelection: LocalDate?,
    onSelectPreset: (LocalDate) -> Unit,
    onOpenPicker: () -> Unit,
) {
    Column(
        modifier = Modifier.verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (!canSelectAny) {
            Text(
                text = stringResource(R.string.native_projectLock_maxReached),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            return
        }
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            for (preset in presets) {
                FilterChip(
                    selected = selectedDate == preset.date,
                    enabled = isInRange(preset.date, minDate, maxDate),
                    onClick = { onSelectPreset(preset.date) },
                    label = { Text(stringResource(preset.labelRes)) },
                )
            }
        }
        OutlinedButton(
            onClick = onOpenPicker,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(stringResource(R.string.native_projectLock_pickDate))
        }
        if (validSelection != null) {
            val formatted = formatProjectLockDate(validSelection)
            Text(
                text = stringResource(R.string.native_projectLock_selectedDate, formatted),
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurface,
            )
            Text(
                text = stringResource(R.string.native_projectLock_warning, formatted, projectTitle),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ProjectLockDatePickerDialog(
    initialDate: LocalDate,
    minDate: LocalDate,
    maxDate: LocalDate,
    onPick: (LocalDate) -> Unit,
    onDismiss: () -> Unit,
) {
    val initialMillis = initialDate.atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli()
    val pickerState =
        rememberDatePickerState(
            initialSelectedDateMillis = initialMillis,
            selectableDates = remember(minDate, maxDate) { lockRangeSelectableDates(minDate, maxDate) },
        )
    DatePickerDialog(
        onDismissRequest = onDismiss,
        confirmButton = {
            TextButton(
                enabled = pickerState.selectedDateMillis != null,
                onClick = {
                    pickerState.selectedDateMillis?.let { millis ->
                        onPick(Instant.ofEpochMilli(millis).atZone(ZoneOffset.UTC).toLocalDate())
                    }
                },
            ) { Text(stringResource(R.string.common_save)) }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(stringResource(R.string.common_cancel))
            }
        },
    ) {
        DatePicker(state = pickerState)
    }
}

private data class LockPreset(
    val labelRes: Int,
    val date: LocalDate,
)

private fun isInRange(
    date: LocalDate,
    minDate: LocalDate,
    maxDate: LocalDate,
): Boolean = !date.isBefore(minDate) && !date.isAfter(maxDate)

private fun defaultLockDate(
    presets: List<LockPreset>,
    minDate: LocalDate,
    maxDate: LocalDate,
    canSelectAny: Boolean,
): LocalDate? {
    if (!canSelectAny) return null
    return presets.firstOrNull { isInRange(it.date, minDate, maxDate) }?.date ?: minDate
}

private fun lockPresets(
    today: LocalDate,
    maxDate: LocalDate,
): List<LockPreset> =
    listOf(
        LockPreset(
            R.string.native_projectLock_presetEndOfWeek,
            today.with(TemporalAdjusters.next(DayOfWeek.MONDAY)).coerceAtMost(maxDate),
        ),
        LockPreset(
            R.string.native_projectLock_preset7Days,
            today.plusDays(PRESET_DAYS_WEEK).coerceAtMost(maxDate),
        ),
        LockPreset(
            R.string.native_projectLock_preset14Days,
            today.plusDays(PRESET_DAYS_FORTNIGHT).coerceAtMost(maxDate),
        ),
        LockPreset(
            R.string.native_projectLock_preset30Days,
            today.plusDays(PRESET_DAYS_MONTH).coerceAtMost(maxDate),
        ),
    )

@OptIn(ExperimentalMaterial3Api::class)
private fun lockRangeSelectableDates(
    minDate: LocalDate,
    maxDate: LocalDate,
): SelectableDates =
    object : SelectableDates {
        override fun isSelectableDate(utcTimeMillis: Long): Boolean {
            val date = Instant.ofEpochMilli(utcTimeMillis).atZone(ZoneOffset.UTC).toLocalDate()
            return isInRange(date, minDate, maxDate)
        }

        override fun isSelectableYear(year: Int): Boolean = year in minDate.year..maxDate.year
    }

/** Formats a project lock unlock date using the locale's medium date style. */
internal fun formatProjectLockDate(date: LocalDate): String =
    date.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM))
