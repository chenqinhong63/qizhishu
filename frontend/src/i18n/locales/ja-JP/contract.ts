// Values copied from zh-CN (not yet translated); keys must match zh-CN so locale key parity holds.
export default {
  contract: {
    title: '合同台账',
    description: '登记合同、到期日与负责人，到期前 30 天、7 天、1 天提醒续签。',
    add: '新建合同',
    searchPlaceholder: '搜索合同名或对方',
    status: {
      active: '履行中',
      expired: '已到期',
      renewed: '已续签',
      terminated: '已终止'
    },
    filters: {
      status: '状态',
      endDateRange: '到期日期',
      endDateFrom: '到期开始日期',
      endDateTo: '到期结束日期',
      sortOrder: '到期排序',
      sortAsc: '最近到期优先',
      sortDesc: '最晚到期优先',
      reset: '重置筛选'
    },
    columns: {
      name: '合同',
      counterparty: '对方',
      amount: '金额',
      endDate: '到期日',
      daysLeft: '剩余',
      status: '状态',
      owner: '负责人',
      updatedAt: '更新时间',
      actions: '操作'
    },
    reminder: {
      'T-30': '30 天后到期',
      'T-7': '7 天后到期',
      'T-1': '明天到期'
    },
    list: {
      total: '共 {total} 份合同',
      empty: '还没有合同',
      emptyHint: '新建合同并填写到期日，系统会在到期前提醒你。',
      noMatch: '没有符合筛选条件的合同'
    },
    actions: {
      open: '打开',
      edit: '编辑',
      delete: '删除'
    },
    deleteConfirm: '确定删除合同「{name}」吗？删除后可在到期提醒里不再出现。',
    detail: {
      back: '返回合同列表',
      notFound: '合同不存在或已被删除。',
      basic: '基本信息',
      expiry: '到期提醒',
      counterparty: '对方',
      customerId: '关联客户',
      amount: '金额',
      startDate: '开始日期',
      endDate: '到期日',
      owner: '负责人',
      status: '状态',
      fileId: '关联文档',
      daysLeft: '剩余天数',
      reminderDue: '本次提醒',
      noReminderDue: '今天没有到期提醒',
      notSet: '未填写'
    },
    messages: {
      loadFailed: '加载合同列表失败',
      loadDetailFailed: '加载合同详情失败',
      createFailed: '创建合同失败',
      updateFailed: '更新合同失败',
      createSuccess: '合同已创建',
      updateSuccess: '合同已更新'
    },
    create: {
      title: '新建合同',
      editTitle: '编辑合同',
      submit: '保存',
      nameRequired: '请填写合同名',
      counterpartyRequired: '请填写对方',
      endDateRequired: '请填写到期日',
      endDateInvalid: '到期日格式应为 YYYY-MM-DD',
      amountInvalid: '金额应为不小于 0 的数字',
      fields: {
        name: '合同名',
        counterparty: '对方',
        customerId: '关联客户 ID',
        amount: '金额',
        startDate: '开始日期',
        endDate: '到期日',
        ownerId: '负责人 ID',
        status: '状态',
        fileId: '关联文档 ID'
      },
      placeholders: {
        name: '例如：年度服务合同',
        counterparty: '例如：某某公司',
        customerId: '可选，填写客户 ID',
        amount: '可选，例如 12000.50',
        ownerId: '可选，留空默认为你',
        fileId: '可选，填写知识库文档 ID'
      }
    }
  }
}
