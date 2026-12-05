export default {
  meeting: {
    title: 'Meeting Minutes',
    description:
      'Paste a meeting transcript, let AI draft the minutes, action items and risks, review them, then archive the result into a knowledge base.',
    add: 'New meeting',
    searchPlaceholder: 'Search meeting titles',
    status: {
      draft: 'Draft',
      generating: 'Generating',
      generated: 'Pending review',
      failed: 'Generation failed',
      confirmed: 'Confirmed',
      archived: 'Archived'
    },
    archiveStatus: {
      not_archived: 'Not archived',
      archiving: 'Archiving',
      archived: 'Archived',
      failed: 'Archive failed'
    },
    filters: {
      status: 'Status',
      archiveStatus: 'Archive',
      project: 'Project',
      customer: 'Customer',
      department: 'Department',
      dateRange: 'Meeting date',
      dateFrom: 'From',
      dateTo: 'To',
      reset: 'Reset filters'
    },
    columns: {
      title: 'Meeting',
      date: 'Date',
      dimensions: 'Project / Customer / Department',
      status: 'Status',
      archive: 'Archive',
      actionItems: 'Action items',
      risks: 'Risks',
      updatedAt: 'Updated',
      actions: 'Actions'
    },
    unassigned: '{count} unassigned',
    list: {
      total: '{total} meetings',
      empty: 'No meetings yet',
      emptyHint: 'Create a meeting and paste its transcript to generate minutes.',
      noMatch: 'No meetings match the filters'
    },
    board: {
      meetings: 'Meetings',
      actions: 'Action board',
      assignee: 'Owner',
      status: 'Progress',
      overdueOnly: 'Overdue only',
      empty: 'No action items match the filters',
      item: 'Action',
      meeting: 'Meeting',
      due: 'Due',
    },
    actions: {
      open: 'Open',
      delete: 'Delete'
    },
    deleteConfirm:
      'Delete the meeting "{title}"? A document already archived to a knowledge base is not removed.',
    messages: {
      loadFailed: 'Failed to load meetings',
      createFailed: 'Failed to create the meeting'
    },
    create: {
      title: 'New meeting',
      fields: {
        title: 'Meeting title',
        date: 'Meeting date',
        project: 'Project',
        customer: 'Customer',
        department: 'Department',
        participants: 'Participants',
        transcript: 'Transcript'
      },
      placeholders: {
        title: 'For example: Weekly sync on the enterprise edition',
        project: 'Optional',
        customer: 'Optional',
        department: 'Optional',
        participants: 'Type a name and press Enter',
        transcript:
          'Paste the transcript here. You can also leave it empty now and add it later in the workbench.'
      },
      transcriptCount: '{count} / {max}',
      importFile: 'Import a text file',
      importHint: 'Plain text (.txt, .md); up to {max} characters.',
      fileReadFailed: 'Could not read the file',
      fileNotText: 'Only .txt and .md files can be imported',
      fileTooLong: 'The file is longer than {max} characters',
      titleRequired: 'Please enter the meeting title',
      titleTooLong: 'The title can have at most {max} characters',
      dimensionTooLong: 'At most {max} characters',
      transcriptTooLong: 'The transcript can have at most {max} characters',
      submit: 'Create draft'
    },
    workbench: {
      notFound: 'This meeting does not exist or has been deleted',
      loadFailed: 'Failed to load the meeting',
      model: {
        label: 'Model used for generation',
        default: 'Workspace default chat model'
      },
      actions: {
        generate: 'Generate minutes with AI',
        regenerate: 'Regenerate',
        retryGenerate: 'Regenerate',
        confirm: 'Confirm minutes',
        unconfirm: 'Withdraw confirmation',
        archive: 'Archive to knowledge base',
        reArchive: 'Archive again (update document)',
        retryArchive: 'Retry archive'
      },
      phase: {
        generatingTitle: 'Generating the minutes…',
        generatingHint: 'This usually takes under a minute. You can leave this page; generation continues in the background.',
        failedTitle: 'Generation failed',
        failedFallback: 'The model did not return a usable result. Please try again. The original transcript is untouched.',
        archiveFailedTitle: 'Archive failed',
        archiveFailedFallback: 'The archive did not complete. The confirmed content is unaffected and you can retry.',
        archivingTitle: 'Archiving to the knowledge base…',
        archivedTitle: 'Archived to the knowledge base',
        openKb: 'Open knowledge base',
        askKb: 'Ask questions',
        lockedHint: 'The minutes are confirmed and locked. Withdraw the confirmation to edit them; archiving again updates the same knowledge base document.',
        draftHint: 'The transcript is ready. Choose a model if you like, then generate the minutes with AI.',
        needTranscript: 'Add the meeting transcript on the left before generating the minutes.',
        readOnly: 'You can only view this meeting. Editing needs the creator or an administrator.'
      },
      tabs: {
        minutes: 'Minutes',
        actions: 'Action items',
        risks: 'Risks and disputes'
      },
      level: {
        high: 'High',
        medium: 'Medium',
        low: 'Low'
      },
      source: {
        manual: 'Added manually',
        edited: 'Edited'
      },
      info: {
        title: 'Meeting details'
      },
      transcript: {
        title: 'Transcript',
        placeholder: 'Paste or type the meeting transcript',
        empty: 'No transcript yet',
        lines: '{count} lines',
        chars: '{count} characters',
        staleHint: 'Editing the transcript does not update existing minutes or evidence line numbers. Regenerate to refresh them.',
        clearHighlight: 'Clear highlight'
      },
      evidence: {
        line: 'Transcript line {line}',
        lines: 'Transcript lines {start}–{end}',
        viewLine: 'View evidence · line {line}',
        viewLines: 'View evidence · lines {start}–{end}',
        unlocated: 'Quote (cannot be located)'
      },
      minutes: {
        summary: 'Summary',
        summaryEmpty: 'No summary yet',
        discussions: 'Discussion',
        conclusions: 'Conclusions',
        noDiscussions: 'No discussion recorded',
        noConclusions: 'No conclusions recorded',
        empty: 'No minutes yet. They appear here after generation, or you can write them by hand.',
        edit: 'Edit minutes',
        topic: 'Topic',
        topicPlaceholder: 'Topic name',
        points: 'Discussion points',
        pointsPlaceholder: 'One point per line',
        conclusion: 'Conclusion',
        conclusionPlaceholder: 'What the meeting concluded',
        hasConflict: 'This conclusion is contested or was not clearly overturned',
        conflictNote: 'Conflict note',
        conflictBadge: 'Conflict',
        addDiscussion: 'Add topic',
        addConclusion: 'Add conclusion',
        remove: 'Remove',
        errors: {
          summaryTooLong: 'The summary can have at most {max} characters',
          topicRequired: 'A topic needs a name',
          contentRequired: 'A conclusion cannot be empty',
          textTooLong: 'Text can have at most {max} characters',
          tooMany: 'Too many entries'
        }
      },
      actionItems: {
        add: 'Add action item',
        addTitle: 'Add action item',
        editTitle: 'Edit action item',
        empty: 'No action items',
        unassignedWarn: '{count} action items have no clear owner',
        assigneeNone: 'Unassigned',
        assigneeAmbiguous: 'Owner unclear',
        dueNone: 'No due date',
        dueAmbiguous: 'Due date unclear',
        dueRaw: 'Original: {raw}',
        deleteConfirm: 'Delete the action item "{title}"?',
        fields: {
          title: 'Action item',
          detail: 'Details',
          assignee: 'Owner',
          dueDate: 'Due date',
          dueDateRaw: 'Time as said in the meeting',
          priority: 'Priority',
          status: 'Progress'
        },
        placeholders: {
          title: 'For example: send the quote by Friday',
          assignee: 'Leave empty for unassigned',
          dueDateRaw: 'For example: by this Friday'
        },
        status: {
          open: 'To do',
          in_progress: 'In progress',
          done: 'Done',
          cancelled: 'Cancelled'
        }
      },
      risks: {
        add: 'Add',
        addTitle: 'Add entry',
        editTitle: 'Edit entry',
        deleteConfirm: 'Delete "{title}"?',
        kinds: {
          risk: 'Risks',
          dispute: 'Disputes',
          open_question: 'Open questions'
        },
        empty: {
          risk: 'No risks',
          dispute: 'No disputes',
          open_question: 'No open questions'
        },
        status: {
          open: 'Open',
          confirmed: 'Confirmed',
          mitigated: 'Mitigated',
          resolved: 'Resolved',
          dismissed: 'Dismissed'
        },
        fields: {
          kind: 'Type',
          title: 'Title',
          description: 'Description',
          severity: 'Severity',
          impact: 'Impact',
          mitigation: 'Suggested response',
          owner: 'Follow-up owner',
          status: 'Status'
        },
        placeholders: {
          title: 'Summarize it in one sentence'
        }
      },
      form: {
        evidence: 'Source in transcript',
        lineStart: 'First line',
        lineEnd: 'Last line',
        lineInvalid: 'Line numbers must be whole numbers above 0, and a last line needs a first line',
        lineOrder: 'The last line cannot come before the first line',
        quote: 'Quote from the transcript (optional)',
        titleRequired: 'This cannot be empty',
        titleTooLong: 'At most {max} characters',
        textTooLong: 'At most {max} characters',
        nameTooLong: 'At most {max} characters'
      },
      regenerate: {
        title: 'Regenerate the minutes?',
        body: 'Regenerating replaces the summary, discussion, conclusions and every action item and risk, including what you edited or added by hand. This cannot be undone.',
        submit: 'Overwrite and regenerate'
      },
      confirm: {
        title: 'Confirm the minutes?',
        body: 'Confirming locks the minutes and allows archiving them to a knowledge base. You can withdraw the confirmation to edit again.',
        warnUnassigned: 'Note: {count} action items have no clear owner.',
        warnOpen: 'Note: {count} open questions are still unresolved.'
      },
      unconfirm: {
        title: 'Withdraw the confirmation?',
        body: 'The minutes become editable again and must be confirmed again before archiving.',
        bodyArchived: 'The minutes become editable again. The archived knowledge base document is kept; confirming and archiving again updates it.'
      },
      archive: {
        title: 'Archive to knowledge base',
        contents: 'Archives the summary, {conclusions} conclusions, {actions} action items and {risks} risk entries.',
        kb: 'Target knowledge base',
        kbPlaceholder: 'Choose a document knowledge base',
        kbRequired: 'Choose a target knowledge base',
        kbLoadFailed: 'Failed to load knowledge bases',
        noKb: 'This workspace has no document knowledge base yet. Create one first.',
        noEmbeddingHint: 'Knowledge bases without an embedding model cannot be searched and are disabled.',
        folder: 'Folder (optional)',
        folderPlaceholder: 'For example: Meetings/Project A',
        extraTags: 'Extra tags',
        extraTagsPlaceholder: 'Type and press Enter',
        autoTags: 'A meeting-minutes type tag plus project, customer and department tags are added automatically.',
        updatesExisting: 'This meeting was archived before. Archiving again updates the existing document instead of creating a duplicate.',
        submit: 'Archive',
        success: 'Archived to the knowledge base',
        failed: 'Archive failed'
      },
      messages: {
        generateStarted: 'Generation started',
        generateFailed: 'Could not start generation',
        confirmed: 'Confirmed',
        confirmFailed: 'Could not confirm',
        unconfirmed: 'Confirmation withdrawn',
        unconfirmFailed: 'Could not withdraw the confirmation',
        saved: 'Saved',
        saveFailed: 'Could not save'
      }
    }
  }
}
