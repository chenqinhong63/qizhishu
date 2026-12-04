export default {
  meeting: {
    title: '会议纪要',
    description: '粘贴会议转写文本，由 AI 整理纪要、待办与风险，人工审阅确认后归档到知识库。',
    add: '新建会议',
    searchPlaceholder: '搜索会议标题',
    status: {
      draft: '草稿',
      generating: '生成中',
      generated: '待审阅',
      failed: '生成失败',
      confirmed: '已确认',
      archived: '已归档'
    },
    archiveStatus: {
      not_archived: '未归档',
      archiving: '归档中',
      archived: '已归档',
      failed: '归档失败'
    },
    filters: {
      status: '状态',
      archiveStatus: '归档',
      project: '项目',
      customer: '客户',
      department: '部门',
      dateRange: '会议日期',
      dateFrom: '开始日期',
      dateTo: '结束日期',
      reset: '重置筛选'
    },
    columns: {
      title: '会议',
      date: '日期',
      dimensions: '项目 / 客户 / 部门',
      status: '状态',
      archive: '归档',
      actionItems: '待办',
      risks: '风险',
      updatedAt: '更新时间',
      actions: '操作'
    },
    unassigned: '{count} 项未分配',
    list: {
      total: '共 {total} 场会议',
      empty: '还没有会议',
      emptyHint: '新建会议并粘贴转写文本，即可生成会议纪要。',
      noMatch: '没有符合筛选条件的会议'
    },
    actions: {
      open: '打开',
      delete: '删除'
    },
    deleteConfirm: '确定删除会议「{title}」吗？已归档到知识库的文档不会被删除。',
    messages: {
      loadFailed: '加载会议列表失败',
      createFailed: '创建会议失败'
    },
    create: {
      title: '新建会议',
      fields: {
        title: '会议标题',
        date: '会议日期',
        project: '项目',
        customer: '客户',
        department: '部门',
        participants: '参会人',
        transcript: '转写文本'
      },
      placeholders: {
        title: '例如：企业版需求周会',
        project: '选填',
        customer: '选填',
        department: '选填',
        participants: '输入姓名后按回车',
        transcript: '在此粘贴会议转写文本。也可以先留空，稍后在工作台补充。'
      },
      transcriptCount: '{count} / {max}',
      importFile: '导入文本文件',
      importHint: '纯文本（.txt、.md），最多 {max} 字。',
      fileReadFailed: '无法读取该文件',
      fileNotText: '仅支持导入 .txt 和 .md 文件',
      fileTooLong: '文件超过 {max} 字上限',
      titleRequired: '请输入会议标题',
      titleTooLong: '标题最多 {max} 个字符',
      dimensionTooLong: '最多 {max} 个字符',
      transcriptTooLong: '转写文本最多 {max} 个字符',
      submit: '创建草稿'
    },
    workbench: {
      notFound: '该会议不存在或已被删除',
      loadFailed: '加载会议失败',
      pendingNotice: '审阅工作台（纪要、待办、风险、确认与归档）将在下一步提供。',
      transcriptLength: '转写文本共 {count} 字'
    }
  }
}
