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
      pendingNotice:
        'The review workbench (minutes, action items, risks, confirm and archive) arrives in the next step.',
      transcriptLength: '{count} characters in the transcript'
    }
  }
}
