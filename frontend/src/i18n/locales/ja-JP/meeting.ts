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
    board: {
      meetings: '会議',
      actions: '対応ボード',
      assignee: '担当',
      status: '進捗',
      overdueOnly: '期限切れのみ',
      empty: '条件に一致する対応はありません',
      item: '対応',
      meeting: '会議',
      due: '期限',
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
      model: {
        label: '生成に使うモデル',
        default: 'ワークスペースの既定チャットモデル'
      },
      actions: {
        generate: 'AI で議事録を生成',
        regenerate: '再生成',
        retryGenerate: '再生成',
        confirm: '結果を確定',
        unconfirm: '確定を取り消す',
        archive: 'ナレッジベースにアーカイブ',
        reArchive: '再アーカイブ（文書を更新）',
        retryArchive: 'アーカイブを再試行'
      },
      phase: {
        generatingTitle: '議事録を生成しています…',
        generatingHint: '通常は 1 分以内に完了します。このページを離れても、生成はバックグラウンドで続きます。',
        failedTitle: '生成に失敗しました',
        failedFallback: 'モデルから有効な結果が得られませんでした。もう一度お試しください。元の文字起こしはそのまま残っています。',
        archiveFailedTitle: 'アーカイブに失敗しました',
        archiveFailedFallback: 'アーカイブが完了しませんでした。確定済みの内容には影響がなく、再試行できます。',
        archivingTitle: 'ナレッジベースにアーカイブしています…',
        archivedTitle: 'ナレッジベースにアーカイブ済み',
        openKb: 'ナレッジベースを開く',
        askKb: '質問する',
        lockedHint: '議事録は確定されロックされています。編集するには確定を取り消してください。再度アーカイブすると同じ文書が更新されます。',
        draftHint: '文字起こしの準備ができました。必要ならモデルを選び、「AI で議事録を生成」を押してください。',
        needTranscript: '議事録を生成する前に、左側で会議の文字起こしを追加してください。',
        readOnly: 'この会議は閲覧のみ可能です。編集には作成者または管理者の権限が必要です。'
      },
      tabs: {
        minutes: '議事録',
        actions: 'アクションアイテム',
        risks: 'リスクと論点'
      },
      level: {
        high: '高',
        medium: '中',
        low: '低'
      },
      source: {
        manual: '手動追加',
        edited: '編集済み'
      },
      info: {
        title: '会議情報'
      },
      transcript: {
        title: '文字起こし',
        placeholder: '会議の文字起こしを貼り付けるか入力してください',
        empty: '文字起こしがまだありません',
        lines: '{count} 行',
        chars: '{count} 文字',
        staleHint: '文字起こしを編集しても、生成済みの議事録や根拠の行番号は自動では更新されません。再生成すると反映されます。',
        clearHighlight: 'ハイライトを解除'
      },
      evidence: {
        line: '原文 {line} 行目',
        lines: '原文 {start}–{end} 行目',
        viewLine: '根拠を見る · {line} 行目',
        viewLines: '根拠を見る · {start}–{end} 行目',
        unlocated: '原文の抜粋（位置を特定できません）'
      },
      minutes: {
        summary: '要約',
        summaryEmpty: '要約はまだありません',
        discussions: '主な議論',
        conclusions: '結論',
        noDiscussions: '議論の記録はありません',
        noConclusions: '結論の記録はありません',
        empty: '議事録はまだありません。生成するとここに表示されます。手動で入力することもできます。',
        edit: '議事録を編集',
        topic: '議題',
        topicPlaceholder: '議題名',
        points: '議論のポイント',
        pointsPlaceholder: '1 行に 1 つのポイント',
        conclusion: '結論',
        conclusionPlaceholder: '会議で出た結論',
        hasConflict: 'この結論には異論があるか、明確に覆されていません',
        conflictNote: '矛盾の説明',
        conflictBadge: '矛盾あり',
        addDiscussion: '議題を追加',
        addConclusion: '結論を追加',
        remove: '削除',
        errors: {
          summaryTooLong: '要約は {max} 文字までです',
          topicRequired: '議題名を入力してください',
          contentRequired: '結論の内容を入力してください',
          textTooLong: 'テキストは {max} 文字までです',
          tooMany: '項目数が上限を超えています'
        }
      },
      actionItems: {
        add: 'アクションを追加',
        addTitle: 'アクションを追加',
        editTitle: 'アクションを編集',
        empty: 'アクションアイテムはありません',
        unassignedWarn: '{count} 件のアクションに明確な担当者がいません',
        assigneeNone: '未割り当て',
        assigneeAmbiguous: '担当者が不明確',
        dueNone: '期限なし',
        dueAmbiguous: '期限が不明確',
        dueRaw: '原文：{raw}',
        deleteConfirm: 'アクション「{title}」を削除しますか？',
        fields: {
          title: 'アクション内容',
          detail: '補足',
          assignee: '担当者',
          dueDate: '期限',
          dueDateRaw: '会議での時間表現',
          priority: '優先度',
          status: '進捗'
        },
        placeholders: {
          title: '例：金曜までに見積書を送付',
          assignee: '空欄は未割り当て',
          dueDateRaw: '例：今週金曜まで'
        },
        status: {
          open: '未着手',
          in_progress: '進行中',
          done: '完了',
          cancelled: '中止'
        }
      },
      risks: {
        add: '追加',
        addTitle: '項目を追加',
        editTitle: '項目を編集',
        deleteConfirm: '「{title}」を削除しますか？',
        kinds: {
          risk: 'リスク',
          dispute: '論点',
          open_question: '要確認事項'
        },
        empty: {
          risk: 'リスクはありません',
          dispute: '論点はありません',
          open_question: '要確認事項はありません'
        },
        status: {
          open: '未対応',
          confirmed: '確認済み',
          mitigated: '軽減済み',
          resolved: '解決済み',
          dismissed: '却下'
        },
        fields: {
          kind: '種類',
          title: 'タイトル',
          description: '説明',
          severity: '深刻度',
          impact: '影響',
          mitigation: '対応案',
          owner: 'フォロー担当',
          status: '状態'
        },
        placeholders: {
          title: '一文で要約'
        }
      },
      form: {
        evidence: '原文の根拠',
        lineStart: '開始行',
        lineEnd: '終了行',
        lineInvalid: '行番号は 1 以上の整数にしてください。終了行を入れる場合は開始行も必要です',
        lineOrder: '終了行は開始行より前にできません',
        quote: '原文の抜粋（任意）',
        titleRequired: '必須項目です',
        titleTooLong: '{max} 文字までです',
        textTooLong: '{max} 文字までです',
        nameTooLong: '{max} 文字までです'
      },
      regenerate: {
        title: '議事録を再生成しますか？',
        body: '再生成すると、要約・議論・結論と、すべてのアクションとリスクが置き換えられます。手動で編集・追加した内容も含まれます。元に戻せません。',
        submit: '上書きして再生成'
      },
      confirm: {
        title: '会議の結果を確定しますか？',
        body: '確定すると議事録がロックされ、ナレッジベースへのアーカイブが可能になります。確定は取り消して再編集できます。',
        warnUnassigned: '注意：{count} 件のアクションに明確な担当者がいません。',
        warnOpen: '注意：{count} 件の要確認事項が未解決です。'
      },
      unconfirm: {
        title: '確定を取り消しますか？',
        body: '議事録が再び編集可能になります。アーカイブするには再度確定が必要です。',
        bodyArchived: '議事録が再び編集可能になります。アーカイブ済みの文書は残り、再確定して再アーカイブするとその文書が更新されます。'
      },
      archive: {
        title: 'ナレッジベースにアーカイブ',
        contents: '要約、結論 {conclusions} 件、アクション {actions} 件、リスク {risks} 件をアーカイブします。',
        kb: 'アーカイブ先ナレッジベース',
        kbPlaceholder: 'ドキュメント型ナレッジベースを選択',
        kbRequired: 'アーカイブ先を選択してください',
        kbLoadFailed: 'ナレッジベースの読み込みに失敗しました',
        noKb: 'このワークスペースにはドキュメント型ナレッジベースがありません。先に作成してください。',
        noEmbeddingHint: '埋め込みモデルが未設定のナレッジベースは検索できないため、選択できません。',
        folder: 'フォルダ（任意）',
        folderPlaceholder: '例：議事録/プロジェクト A',
        extraTags: '追加タグ',
        extraTagsPlaceholder: '入力して Enter',
        autoTags: '「議事録」タイプのタグと、プロジェクト・顧客・部門のタグが自動で付きます。',
        updatesExisting: 'この会議は以前にアーカイブ済みです。再度アーカイブすると、重複せず既存の文書が更新されます。',
        submit: 'アーカイブする',
        success: 'ナレッジベースにアーカイブしました',
        failed: 'アーカイブに失敗しました'
      },
      messages: {
        generateStarted: '生成を開始しました',
        generateFailed: '生成を開始できませんでした',
        confirmed: '確定しました',
        confirmFailed: '確定できませんでした',
        unconfirmed: '確定を取り消しました',
        unconfirmFailed: '確定を取り消せませんでした',
        saved: '保存しました',
        saveFailed: '保存できませんでした'
      }
    }
  }
}
