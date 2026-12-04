import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import apiDocs from './apiDocs'
import about from './about'
import misc from './misc'
import agent from './agent'
import desktopAuth from './desktopAuth'

export default {
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  ...apiDocs,
  ...about,
  admin,
  // agent.ts 自带 `agent` 外层键 ⇒ 必须展开（写成 `agent,` 会变成 agent.agent.*）
  ...agent,
  ...desktopAuth,
  ...misc,
}
