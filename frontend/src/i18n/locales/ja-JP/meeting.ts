export default {
  meeting: {
    title: '議事録',
    description:
      '会議の文字起こしを貼り付けると、AI が議事録・アクションアイテム・リスクを作成します。内容を確認して承認し、ナレッジベースにアーカイブします。',
    add: '会議を作成',
    searchPlaceholder: '会議タイトルを検索',
    status: {
      draft: '下書き',
      generating: '生成中',
      generated: 'レビュー待ち',
      failed: '生成に失敗',
      confirmed: '確定済み',
      archived: 'アーカイブ済み'
    },
    archiveStatus: {
      not_archived: '未アーカイブ',
      archiving: 'アーカイブ中',
      archived: 'アーカイブ済み',
      failed: 'アーカイブ失敗'
    },
    filters: {
      status: 'ステータス',
      archiveStatus: 'アーカイブ',
      project: 'プロジェクト',
      customer: '顧客',
      department: '部門',
      dateRange: '会議日',
      dateFrom: '開始日',
      dateTo: '終了日',
      reset: 'フィルターをリセット'
    },
    columns: {
      title: '会議',
      date: '日付',
      dimensions: 'プロジェクト / 顧客 / 部門',
      status: 'ステータス',
      archive: 'アーカイブ',
      actionItems: 'アクション',
      risks: 'リスク',
      updatedAt: '更新日時',
      actions: '操作'
    },
    unassigned: '{count} 件が未割り当て',
    list: {
      total: '会議 {total} 件',
      empty: '会議はまだありません',
      emptyHint: '会議を作成して文字起こしを貼り付けると、議事録を生成できます。',
      noMatch: '条件に一致する会議がありません'
    },
    actions: {
      open: '開く',
      delete: '削除'
    },
    deleteConfirm:
      '会議「{title}」を削除しますか？ナレッジベースにアーカイブ済みのドキュメントは削除されません。',
    messages: {
      loadFailed: '会議一覧の読み込みに失敗しました',
      createFailed: '会議の作成に失敗しました'
    },
    create: {
      title: '会議を作成',
      fields: {
        title: '会議タイトル',
        date: '会議日',
        project: 'プロジェクト',
        customer: '顧客',
        department: '部門',
        participants: '参加者',
        transcript: '文字起こし'
      },
      placeholders: {
        title: '例：エンタープライズ版の定例会議',
        project: '任意',
        customer: '任意',
        department: '任意',
        participants: '名前を入力して Enter',
        transcript: 'ここに文字起こしを貼り付けます。空のまま作成し、後でワークベンチで追加することもできます。'
      },
      transcriptCount: '{count} / {max}',
      importFile: 'テキストファイルを読み込む',
      importHint: 'プレーンテキスト（.txt、.md）、最大 {max} 文字。',
      fileReadFailed: 'ファイルを読み込めませんでした',
      fileNotText: '読み込めるのは .txt と .md ファイルのみです',
      fileTooLong: 'ファイルが {max} 文字の上限を超えています',
      titleRequired: '会議タイトルを入力してください',
      titleTooLong: 'タイトルは {max} 文字以内で入力してください',
      dimensionTooLong: '{max} 文字以内で入力してください',
      transcriptTooLong: '文字起こしは {max} 文字以内で入力してください',
      submit: '下書きを作成'
    },
    workbench: {
      notFound: 'この会議は存在しないか、削除されました',
      loadFailed: '会議の読み込みに失敗しました',
      pendingNotice:
        'レビュー用ワークベンチ（議事録、アクション、リスク、確定、アーカイブ）は次のステップで提供されます。',
      transcriptLength: '文字起こし {count} 文字'
    }
  }
}
