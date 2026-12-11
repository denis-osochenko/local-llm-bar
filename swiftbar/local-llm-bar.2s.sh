#!/bin/bash
# <xbar.title>local-llm-bar</xbar.title>
# <xbar.desc>GPU and llama-server monitor. Shows nothing when the box is down.</xbar.desc>
# <swiftbar.hideAbout>true</swiftbar.hideAbout>
# <swiftbar.hideRunInTerminal>true</swiftbar.hideRunInTerminal>
# <swiftbar.hideLastUpdated>true</swiftbar.hideLastUpdated>
# <swiftbar.hideDisablePlugin>true</swiftbar.hideDisablePlugin>
# <swiftbar.hideSwiftBar>true</swiftbar.hideSwiftBar>
# <swiftbar.environment>[BOX=192.168.1.10:8090]</swiftbar.environment>
[ -n "${BOX:-}" ] || exit 0
curl -sf --max-time 1 "http://${BOX}/swiftbar" || true
