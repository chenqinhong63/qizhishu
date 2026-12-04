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
      pendingNotice: '審閱工作台（紀要、待辦、風險、確認與歸檔）將在下一步提供。',
      transcriptLength: '逐字稿共 {count} 字'
    }
  }
}
