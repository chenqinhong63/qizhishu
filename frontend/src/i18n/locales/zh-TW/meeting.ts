export default {
  meeting: {
    title: '會議紀要',
    description: '貼上會議逐字稿，由 AI 整理紀要、待辦與風險，人工審閱確認後歸檔到知識庫。',
    add: '新增會議',
    searchPlaceholder: '搜尋會議標題',
    status: {
      draft: '草稿',
      generating: '產生中',
      generated: '待審閱',
      failed: '產生失敗',
      confirmed: '已確認',
      archived: '已歸檔'
    },
    archiveStatus: {
      not_archived: '未歸檔',
      archiving: '歸檔中',
      archived: '已歸檔',
      failed: '歸檔失敗'
    },
    filters: {
      status: '狀態',
      archiveStatus: '歸檔',
      project: '專案',
      customer: '客戶',
      department: '部門',
      dateRange: '會議日期',
      dateFrom: '開始日期',
      dateTo: '結束日期',
      reset: '重設篩選'
    },
    columns: {
      title: '會議',
      date: '日期',
      dimensions: '專案 / 客戶 / 部門',
      status: '狀態',
      archive: '歸檔',
      actionItems: '待辦',
      risks: '風險',
      updatedAt: '更新時間',
      actions: '操作'
    },
    unassigned: '{count} 項未分配',
    list: {
      total: '共 {total} 場會議',
      empty: '還沒有會議',
      emptyHint: '新增會議並貼上逐字稿，即可產生會議紀要。',
      noMatch: '沒有符合篩選條件的會議'
    },
    board: {
      meetings: '會議',
      actions: '待辦看板',
      assignee: '負責人',
      status: '進度',
      overdueOnly: '只看逾期',
      empty: '沒有符合條件的待辦',
      item: '待辦',
      meeting: '來源會議',
      due: '截止日期',
    },
    actions: {
      open: '開啟',
      delete: '刪除'
    },
    deleteConfirm: '確定刪除會議「{title}」嗎？已歸檔到知識庫的文件不會被刪除。',
    messages: {
      loadFailed: '載入會議列表失敗',
      createFailed: '建立會議失敗'
    },
    create: {
      title: '新增會議',
      fields: {
        title: '會議標題',
        date: '會議日期',
        project: '專案',
        customer: '客戶',
        department: '部門',
        participants: '與會人員',
        transcript: '逐字稿'
      },
      placeholders: {
        title: '例如：企業版需求週會',
        project: '選填',
        customer: '選填',
        department: '選填',
        participants: '輸入姓名後按 Enter',
        transcript: '在此貼上會議逐字稿。也可以先留空，稍後在工作台補充。'
      },
      transcriptCount: '{count} / {max}',
      importFile: '匯入文字檔',
      importHint: '純文字（.txt、.md），最多 {max} 字。',
      fileReadFailed: '無法讀取該檔案',
      fileNotText: '僅支援匯入 .txt 和 .md 檔案',
      fileTooLong: '檔案超過 {max} 字上限',
      titleRequired: '請輸入會議標題',
      titleTooLong: '標題最多 {max} 個字元',
      dimensionTooLong: '最多 {max} 個字元',
      transcriptTooLong: '逐字稿最多 {max} 個字元',
      submit: '建立草稿'
    },
    workbench: {
      notFound: '該會議不存在或已被刪除',
      loadFailed: '載入會議失敗',
      model: {
        label: '生成所用模型',
        default: '空間預設對話模型'
      },
      actions: {
        generate: 'AI 生成紀要',
        regenerate: '重新生成',
        retryGenerate: '重新生成',
        confirm: '確認結果',
        unconfirm: '撤回確認',
        archive: '歸檔到知識庫',
        reArchive: '再次歸檔（更新文件）',
        retryArchive: '重試歸檔'
      },
      phase: {
        generatingTitle: '正在生成會議紀要…',
        generatingHint: '通常不到一分鐘。可以離開此頁，生成會在背景繼續。',
        failedTitle: '生成失敗',
        failedFallback: '模型未能給出可用結果，請重試。原始轉寫文字完好保留。',
        archiveFailedTitle: '歸檔失敗',
        archiveFailedFallback: '歸檔沒有成功，已確認的內容未受影響，可以重試。',
        archivingTitle: '正在歸檔到知識庫…',
        archivedTitle: '已歸檔到知識庫',
        openKb: '前往知識庫',
        askKb: '開始問答',
        lockedHint: '紀要已確認並鎖定。如需修改，請先撤回確認；再次歸檔會更新同一篇知識庫文件。',
        draftHint: '轉寫文字已就緒，選擇模型後點擊「AI 生成紀要」。',
        needTranscript: '請先在左側補充會議轉寫文字，再生成紀要。',
        readOnly: '你只能檢視這場會議。編輯需要建立者或管理員權限。'
      },
      tabs: {
        minutes: '會議紀要',
        actions: '待辦事項',
        risks: '風險與爭議'
      },
      level: {
        high: '高',
        medium: '中',
        low: '低'
      },
      source: {
        manual: '手動新增',
        edited: '已編輯'
      },
      info: {
        title: '會議資訊'
      },
      transcript: {
        title: '轉寫文字',
        placeholder: '貼上或輸入會議轉寫文字',
        empty: '還沒有轉寫文字',
        lines: '{count} 行',
        chars: '{count} 字',
        staleHint: '修改轉寫文字不會自動更新已生成的紀要和證據行號，需要重新生成才會更新。',
        clearHighlight: '取消醒目提示'
      },
      evidence: {
        line: '原文第 {line} 行',
        lines: '原文第 {start}–{end} 行',
        viewLine: '檢視證據 · 第 {line} 行',
        viewLines: '檢視證據 · 第 {start}–{end} 行',
        unlocated: '原文摘錄（無法定位）'
      },
      minutes: {
        summary: '會議摘要',
        summaryEmpty: '暫無摘要',
        discussions: '核心討論',
        conclusions: '會議結論',
        noDiscussions: '暫無討論內容',
        noConclusions: '暫無結論',
        empty: '還沒有紀要內容。生成後會顯示在這裡，也可以手動填寫。',
        edit: '編輯紀要',
        topic: '議題',
        topicPlaceholder: '議題名稱',
        points: '討論要點',
        pointsPlaceholder: '每行一條要點',
        conclusion: '結論',
        conclusionPlaceholder: '會議形成的結論',
        hasConflict: '該結論存在衝突或未被明確推翻',
        conflictNote: '衝突說明',
        conflictBadge: '存在衝突',
        addDiscussion: '新增議題',
        addConclusion: '新增結論',
        remove: '移除',
        errors: {
          summaryTooLong: '摘要最多 {max} 個字元',
          topicRequired: '議題名稱不能為空',
          contentRequired: '結論內容不能為空',
          textTooLong: '內容最多 {max} 個字元',
          tooMany: '條目數量超過上限'
        }
      },
      actionItems: {
        add: '新增待辦',
        addTitle: '新增待辦',
        editTitle: '編輯待辦',
        empty: '暫無待辦事項',
        unassignedWarn: '{count} 項待辦沒有明確負責人',
        assigneeNone: '未分配',
        assigneeAmbiguous: '負責人不明確',
        dueNone: '未指定截止時間',
        dueAmbiguous: '截止時間不明確',
        dueRaw: '原文：{raw}',
        deleteConfirm: '確定刪除待辦「{title}」嗎？',
        fields: {
          title: '待辦內容',
          detail: '補充說明',
          assignee: '負責人',
          dueDate: '截止日期',
          dueDateRaw: '原文時間表述',
          priority: '優先級',
          status: '進度'
        },
        placeholders: {
          title: '例如：週五前發送報價單',
          assignee: '留空表示未分配',
          dueDateRaw: '例如：本週五前'
        },
        status: {
          open: '待開始',
          in_progress: '進行中',
          done: '已完成',
          cancelled: '已取消'
        }
      },
      risks: {
        add: '新增',
        addTitle: '新增條目',
        editTitle: '編輯條目',
        deleteConfirm: '確定刪除「{title}」嗎？',
        kinds: {
          risk: '潛在風險',
          dispute: '爭議點',
          open_question: '待確認事項'
        },
        empty: {
          risk: '暫無風險',
          dispute: '暫無爭議',
          open_question: '暫無待確認事項'
        },
        status: {
          open: '未處理',
          confirmed: '已確認',
          mitigated: '已緩解',
          resolved: '已解決',
          dismissed: '已忽略'
        },
        fields: {
          kind: '類型',
          title: '標題',
          description: '描述',
          severity: '嚴重程度',
          impact: '影響',
          mitigation: '應對建議',
          owner: '跟進人',
          status: '狀態'
        },
        placeholders: {
          title: '一句話概括'
        }
      },
      form: {
        evidence: '原文依據',
        lineStart: '起始行',
        lineEnd: '結束行',
        lineInvalid: '行號必須是大於 0 的整數，且填寫結束行時必須先填起始行',
        lineOrder: '結束行不能早於起始行',
        quote: '原文摘錄（選填）',
        titleRequired: '此項不能為空',
        titleTooLong: '最多 {max} 個字元',
        textTooLong: '內容最多 {max} 個字元',
        nameTooLong: '最多 {max} 個字元'
      },
      regenerate: {
        title: '重新生成紀要？',
        body: '重新生成會取代摘要、討論、結論以及全部待辦和風險，包括你手動修改和新增的內容。此操作無法復原。',
        submit: '覆蓋並重新生成'
      },
      confirm: {
        title: '確認會議結果？',
        body: '確認後紀要會被鎖定，之後才能歸檔到知識庫。需要修改時可以撤回確認。',
        warnUnassigned: '注意：有 {count} 項待辦沒有明確負責人。',
        warnOpen: '注意：還有 {count} 項待確認事項未處理。'
      },
      unconfirm: {
        title: '撤回確認？',
        body: '撤回後紀要回到可編輯狀態，需要重新確認才能歸檔。',
        bodyArchived: '撤回後紀要回到可編輯狀態。已歸檔的知識庫文件會保留，重新確認並再次歸檔會更新這篇文件。'
      },
      archive: {
        title: '歸檔到知識庫',
        contents: '將歸檔摘要、{conclusions} 條結論、{actions} 項待辦和 {risks} 條風險條目。',
        kb: '目標知識庫',
        kbPlaceholder: '選擇文件類知識庫',
        kbRequired: '請選擇目標知識庫',
        kbLoadFailed: '載入知識庫列表失敗',
        noKb: '目前空間沒有可用的文件類知識庫，請先建立一個。',
        noEmbeddingHint: '未設定向量模型的知識庫無法被檢索，已停用。',
        folder: '資料夾（選填）',
        folderPlaceholder: '例如：會議紀要/專案 A',
        extraTags: '附加標籤',
        extraTagsPlaceholder: '輸入後按 Enter',
        autoTags: '會自動加上「會議紀要」類型標籤，以及專案、客戶、部門標籤。',
        updatesExisting: '這場會議之前已經歸檔過，再次歸檔會更新原來的文件，不會產生重複。',
        submit: '開始歸檔',
        success: '已歸檔到知識庫',
        failed: '歸檔失敗'
      },
      messages: {
        generateStarted: '已開始生成',
        generateFailed: '啟動生成失敗',
        confirmed: '已確認',
        confirmFailed: '確認失敗',
        unconfirmed: '已撤回確認',
        unconfirmFailed: '撤回確認失敗',
        saved: '已儲存',
        saveFailed: '儲存失敗'
      }
    }
  }
}
