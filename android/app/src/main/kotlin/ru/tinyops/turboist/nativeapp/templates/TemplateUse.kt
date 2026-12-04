package ru.tinyops.turboist.nativeapp.templates

import ru.tinyops.turboist.core.sync.write.WriteRefused

/**
 * Turning a template into work under a task the user is looking at.
 *
 * A separate port from the templates screen's [TemplateActions] because the task
 * screen names a parent rather than a project: the template becomes a subtask
 * tree of that task, and the placement is read from the parent.
 */
fun interface TemplateUse {
    /** Adds the template's tree under [parentLocalId] and returns the new root's local id. */
    suspend fun instantiateUnder(
        templateLocalId: Long,
        parentLocalId: Long,
    ): Long

    companion object {
        /**
         * What a screen composed without the template surface behind it gets.
         *
         * It refuses rather than quietly doing nothing: a gesture that reports
         * success and leaves no work behind is worse than one that says it did
         * not happen.
         */
        val Unavailable: TemplateUse =
            TemplateUse { _, _ -> throw WriteRefused.Invalid("this screen has no template surface behind it") }
    }
}
