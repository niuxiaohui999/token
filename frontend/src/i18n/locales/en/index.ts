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
  // agent.ts already carries the outer `agent` key ⇒ must spread (writing `agent,` yields agent.agent.*)
  ...agent,
  ...desktopAuth,
  ...misc,
}
