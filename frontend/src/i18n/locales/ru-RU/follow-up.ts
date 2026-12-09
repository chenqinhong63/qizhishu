// Values copied from zh-CN (not yet translated); keys must match zh-CN so locale key parity holds.
export default {
  followUp: {
    title: '跟进记录',
    add: '写跟进',
    empty: '还没有跟进记录',
    emptyHint: '写一条跟进，30 秒就能记一次。',
    columns: {
      result: '跟进结果',
      note: '备注',
      nextFollow: '下次跟进',
      createdAt: '记录时间'
    },
    create: {
      title: '写跟进',
      editTitle: '编辑跟进',
      fields: {
        result: '跟进结果',
        nextFollow: '下次跟进',
        note: '备注'
      },
      placeholders: {
        result: '例如：电话聊过，客户要报价',
        note: '补充说明（可选）'
      },
      resultRequired: '请填写跟进结果',
      nextFollowAtRequired: '请选择下次跟进时间',
      resultTooLong: '跟进结果最多 {max} 个字',
      noteTooLong: '备注最多 {max} 个字',
      submit: '保存跟进',
      update: '保存修改'
    },
    messages: {
      loadFailed: '加载跟进记录失败',
      createFailed: '保存跟进失败',
      createSuccess: '已保存跟进',
      updateFailed: '保存修改失败',
      updateSuccess: '已保存修改',
      deleteFailed: '删除跟进失败',
      deleteSuccess: '已删除跟进'
    },
    deleteConfirm: '确定删除这条跟进记录吗？'
  }
}
