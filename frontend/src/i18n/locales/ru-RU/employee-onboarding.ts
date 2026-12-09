// Values copied from zh-CN (not yet translated); keys must match zh-CN so locale key parity holds.
export default {
  'employee-onboarding': {
    title: '入职清单',
    description: '给每位新员工一份入职清单：材料、账号、设备、培训，缺什么、谁负责、逾没逾期一眼看清。',
    add: '新建入职清单',
    addItem: '新增一项',
    searchPlaceholder: '搜索新员工或清单事项',
    done: '已完成',
    undone: '未完成',
    overdue: '已逾期',
    dueSoon: '入职前 3 天',
    filters: {
      done: '完成状态',
      all: '全部',
      overdueOnly: '只看逾期',
      employeeName: '新员工',
      joinDateRange: '入职日期',
      dateFrom: '开始日期',
      dateTo: '结束日期',
      reset: '重置筛选'
    },
    columns: {
      employee: '新员工',
      item: '清单事项',
      joinDate: '入职日期',
      dueDate: '截止日期',
      status: '状态',
      owner: '负责人',
      updatedAt: '更新时间',
      actions: '操作'
    },
    list: {
      total: '共 {total} 项',
      empty: '还没有入职清单',
      emptyHint: '新建一份入职清单，系统会按通用模板一次建好 8 项。',
      noMatch: '没有符合筛选条件的清单'
    },
    detail: {
      title: '入职清单详情',
      back: '返回列表',
      summary: '共 {total} 项，已完成 {done} 项，逾期 {overdue} 项',
      markDone: '勾选完成',
      reopen: '重新打开',
      doneAt: '完成时间',
      notFound: '找不到这项入职清单'
    },
    actions: {
      open: '打开',
      delete: '删除',
      toggleDone: '勾选'
    },
    deleteConfirm: '确定删除「{employee}」的「{item}」吗？',
    messages: {
      loadFailed: '加载入职清单失败',
      createFailed: '新建入职清单失败',
      updateFailed: '更新入职清单失败',
      deleteFailed: '删除入职清单失败'
    },
    create: {
      title: '新建入职清单',
      itemTitle: '新增一项',
      employeeNameRequired: '请填写新员工姓名',
      joinDateRequired: '请填写入职日期',
      itemRequired: '请填写清单事项',
      fields: {
        employeeName: '新员工姓名',
        joinDate: '入职日期',
        item: '清单事项',
        dueDate: '截止日期',
        owner: '负责人'
      },
      placeholders: {
        employeeName: '例如：张三',
        item: '例如：提交身份证复印件',
        owner: '留空则默认为你'
      },
      templateHint: '按通用模板一次建好 8 项：材料在入职前 3 天到期，其余在入职当天到期，入职培训在入职后 7 天到期。',
      submit: '新建清单',
      submitItem: '新增',
      cancel: '取消'
    }
  }
}
