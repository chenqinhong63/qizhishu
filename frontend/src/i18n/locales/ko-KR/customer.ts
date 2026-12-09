// Values copied from zh-CN (not yet translated); keys must match zh-CN so locale key parity holds.
export default {
  customer: {
    title: '客户',
    description: '销售跟进的客户与商机：谁负责、到哪一步了、上次什么时候跟进过。',
    add: '新建客户',
    searchPlaceholder: '搜索客户或联系人',
    status: {
      lead: '线索',
      following_up: '跟进中',
      quoted: '已报价',
      won: '已成交',
      lost: '已丢单'
    },
    valueLevel: {
      high: '高价值',
      medium: '中价值',
      low: '低价值'
    },
    filters: {
      status: '阶段',
      valueLevel: '价值',
      reset: '重置筛选'
    },
    columns: {
      name: '客户',
      contact: '联系人',
      stage: '阶段',
      valueLevel: '价值',
      amount: '金额',
      lastFollowed: '上次跟进',
      nextFollow: '下次跟进',
      updatedAt: '更新时间',
      actions: '操作'
    },
    list: {
      total: '共 {total} 个客户',
      empty: '还没有客户',
      emptyHint: '新建客户开始跟进，30 秒就能记一次。',
      noMatch: '没有符合筛选条件的客户'
    },
    actions: {
      open: '打开',
      delete: '删除',
      save: '保存',
      back: '返回客户列表'
    },
    deleteConfirm: '确定删除客户「{name}」吗？跟进记录不会跟着删除。',
    messages: {
      loadFailed: '加载客户列表失败',
      loadDetailFailed: '加载客户失败',
      createFailed: '创建客户失败',
      updateFailed: '保存客户失败',
      updateSuccess: '已保存'
    },
    create: {
      title: '新建客户',
      fields: {
        name: '客户名称',
        contactName: '联系人',
        contactWay: '联系方式',
        stage: '阶段',
        valueLevel: '价值',
        amount: '金额'
      },
      placeholders: {
        name: '例如：广州番禺某电商公司',
        contactName: '联系人姓名',
        contactWay: '电话或微信',
        amount: '留空表示暂无金额'
      },
      nameRequired: '请填写客户名称',
      nameTooLong: '客户名称最多 {max} 个字',
      fieldTooLong: '联系人或联系方式最多 {max} 个字',
      amountNegative: '金额不能为负数',
      submit: '创建客户'
    },
    detail: {
      title: '客户详情',
      followupsComing: '跟进记录（下一步做）'
    }
  }
}
