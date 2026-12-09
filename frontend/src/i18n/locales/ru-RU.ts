import common from './ru-RU/common.ts'
import auth from './ru-RU/auth.ts'
import chat from './ru-RU/chat.ts'
import agent from './ru-RU/agent.ts'
import knowledge from './ru-RU/knowledge.ts'
import datasource from './ru-RU/datasource.ts'
import model from './ru-RU/model.ts'
import settings from './ru-RU/settings.ts'
import system from './ru-RU/system.ts'
import meeting from './ru-RU/meeting.ts'
import employee from './ru-RU/employee.ts'
import customer from './ru-RU/customer.ts'
import contract from './ru-RU/contract.ts'
import employeeOnboarding from './ru-RU/employee-onboarding.ts'
import followUp from './ru-RU/follow-up.ts'

export default {
  ...common,
  ...auth,
  ...chat,
  ...agent,
  ...knowledge,
  ...datasource,
  ...model,
  ...settings,
  ...system,
  ...meeting,
  ...employee,
  ...customer,
  ...contract,
  ...employeeOnboarding,
  ...followUp,
}
