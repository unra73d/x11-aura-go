-- Wi-Fi
local st = {
	ssid = "",
	nets = {},
	scanning = false,
	busy = "",
	err = "",
	iface = nil,
	radio = { on = true, hard = false },
	connected = false,
	refreshing = false,
	open = false, -- the menu
}

local errPassword = "wrong password"
local errTimeout = "no answer from the network"
local errNotSaved = "connected, but the network could not be saved"
local errNoWifi = "no NetworkManager or wpa_supplicant socket"
local errNoAnswer = "wpa_supplicant does not answer"

local function trim(s)
	return (s or ""):gsub("^%s+", ""):gsub("%s+$", "")
end

local function printable(s)
	return (s or ""):gsub("[%z\1-\31\127]", "?")
end

local function firstLine(s)
	return trim((s or ""):match("([^\r\n]*)") or "")
end

local function splitLines(s)
	local out = {}
	for line in (s or ""):gmatch("[^\r\n]+") do
		out[#out + 1] = line
	end
	return out
end

-- lastLine is the last line of the output, printable
local function lastLine(s)
	local lines = splitLines(s)
	return printable(trim(lines[#lines] or s))
end

local function hex(s)
	return (s:gsub(".", function(ch) return string.format("%02x", ch:byte()) end))
end

local function unescape(s)
	local out = {}
	local i = 1
	while i <= #s do
		local ch = s:sub(i, i)
		if ch ~= "\\" or i == #s then
			out[#out + 1] = ch
			i = i + 1
		else
			local n = s:sub(i + 1, i + 1)
			if n == "n" then out[#out + 1] = "\n"; i = i + 2
			elseif n == "r" then out[#out + 1] = "\r"; i = i + 2
			elseif n == "t" then out[#out + 1] = "\t"; i = i + 2
			elseif n == "e" then out[#out + 1] = string.char(27); i = i + 2
			elseif n == "x" and i + 3 <= #s then
				local v = tonumber(s:sub(i + 2, i + 3), 16)
				if v then out[#out + 1] = string.char(v); i = i + 4
				else out[#out + 1] = "\\x"; i = i + 3 end
			else
				out[#out + 1] = n
				i = i + 2
			end
		end
	end
	return table.concat(out)
end

local function bare(line)
	local s = trim(line)
	while s:match("^[^%s><]*>%s") do
		s = s:gsub("^[^%s><]*>%s+", "", 1)
	end
	return s
end

local function has(s, sub)
	return s:find(sub, 1, true) ~= nil
end

local function starts(s, sub)
	return s:sub(1, #sub) == sub
end

local function refused(name)
	return "wpa_supplicant refused " .. name:upper()
end

-- --- discover the interface and the program ---

local function withIface(cb)
	if st.iface then
		return cb(st.iface)
	end
	local cmd = [[for d in /sys/class/net/*; do if [ -e "$d/phy80211" ]; then basename "$d"; break; fi; done]]
	aura.run(cmd, function(out)
		local name = firstLine(out)
		if name ~= "" then
			st.iface = name
		end
		cb(name)
	end)
end

local function readRadio(iface, cb)
	local cmd = [[found=0; hard=0; on=0; for d in /sys/class/rfkill/rfkill*; do t=$(cat "$d/type" 2>/dev/null); [ "$t" = "wlan" ] || continue; found=1; h=$(cat "$d/hard" 2>/dev/null); s=$(cat "$d/soft" 2>/dev/null); if [ "$h" = "1" ]; then hard=1; elif [ "$s" = "0" ]; then on=1; fi; done; echo "$found $hard $on"]]
	aura.run(cmd, function(out)
		local found, hard, unblocked = firstLine(out):match("(%d+)%s+(%d+)%s+(%d+)")
		local present = found == "1"
		-- without rfkill, the interface itself says whether the radio is on
		local on = iface ~= ""
		if present then
			on = unblocked == "1"
		end
		cb({ on = on, hard = hard == "1" })
	end)
end

local function isConnected(iface)
	local f = io.open("/sys/class/net/" .. iface .. "/operstate", "rb")
	if not f then
		return false
	end
	local s = trim(f:read("*a"))
	f:close()
	return s == "up"
end

local function setRadio(on, cb)
	local f, err = io.open("/dev/rfkill", "wb")
	if not f then
		return cb(tostring(err or "cannot open /dev/rfkill"))
	end
	local ev = string.char(0, 0, 0, 0, 1, 3, on and 0 or 1, 0)
	local ok, werr = f:write(ev)
	f:close()
	if not ok then
		return cb(tostring(werr))
	end
	cb(nil)
end

-- --- networks ---

-- tidy drops the hidden and the repeated networks, and puts the connected first,
-- then the saved, then the others; the strongest first in each group, at most 15
local function tidy(list)
	local out = {}
	for i, n in ipairs(list) do
		if trim((n.ssid:gsub("%z", ""))) ~= "" then
			n.idx = i
			out[#out + 1] = n
		end
	end
	table.sort(out, function(a, b)
		if a.signal ~= b.signal then
			return a.signal > b.signal
		end
		return a.idx < b.idx
	end)
	local seen, uniq = {}, {}
	for _, n in ipairs(out) do
		if not seen[n.ssid] then
			seen[n.ssid] = true
			uniq[#uniq + 1] = n
		end
	end
	local groups = { {}, {}, {} }
	for _, n in ipairs(uniq) do
		local g = n.current and 1 or (n.known and 2 or 3)
		table.insert(groups[g], n)
	end
	local res = {}
	for _, g in ipairs(groups) do
		for _, n in ipairs(g) do
			if #res < 15 then
				res[#res + 1] = n
			end
		end
	end
	return res
end

-- --- NetworkManager ---

local function nmFields(line)
	local f = { "" }
	local i = 1
	while i <= #line do
		local ch = line:sub(i, i)
		if ch == "\\" and i < #line then
			i = i + 1
			f[#f] = f[#f] .. line:sub(i, i)
		elseif ch == ":" then
			f[#f + 1] = ""
		else
			f[#f] = f[#f] .. ch
		end
		i = i + 1
	end
	return f
end

-- nmRows are the lines of a device list that have the four fields
local function nmRows(out)
	local rows = {}
	for _, line in ipairs(splitLines(out)) do
		local f = nmFields(line)
		if #f == 4 then
			rows[#rows + 1] = f
		end
	end
	return rows
end

local function nmCheck(out, ok)
	if ok then
		return nil
	end
	local s = trim(out)
	if has(s, "Secrets were required") or has(s, "property is invalid") then
		return errPassword
	end
	return s ~= "" and lastLine(s) or "nmcli failed"
end

-- nmCall runs an nmcli command and calls cb with its error, if any
local function nmCall(cmd, cb, input)
	aura.run(cmd, function(out, ok) cb(nmCheck(out, ok)) end, input)
end

-- nmSaved calls cb with the saved Wi-Fi networks, the UUID of each by its name
local function nmSaved(cb)
	aura.run("LC_ALL=C nmcli -t -f UUID,TYPE connection show 2>/dev/null", function(out)
		local uuids = {}
		for _, line in ipairs(splitLines(out)) do
			local f = nmFields(line)
			if #f == 2 and f[2] == "802-11-wireless" then
				uuids[#uuids + 1] = f[1]
			end
		end
		local saved = {}
		local function nextOne(i)
			if i > #uuids then
				return cb(saved)
			end
			local uuid = uuids[i]
			local cmd = "LC_ALL=C nmcli -g 802-11-wireless.ssid connection show uuid " .. aura.quote(uuid) .. " 2>/dev/null"
			aura.run(cmd, function(out2, ok2)
				if ok2 then
					saved[nmFields(trim(out2))[1]] = uuid
				end
				nextOne(i + 1)
			end)
		end
		nextOne(1)
	end)
end

local function nmCurrent(iface, cb)
	local cmd = "LC_ALL=C nmcli -t -f IN-USE,SIGNAL,SECURITY,SSID device wifi list ifname " .. aura.quote(iface) .. " --rescan no 2>/dev/null"
	aura.run(cmd, function(out, ok)
		local ssid = ""
		for _, f in ipairs(ok and nmRows(out) or {}) do
			if f[1] == "*" then
				ssid = f[4]
				break
			end
		end
		cb(ssid)
	end)
end

-- nmScan looks for the networks with a new scan, and calls cb(err, nets)
local function nmScan(iface, cb)
	nmSaved(function(saved)
		local cmd = "LC_ALL=C nmcli -t -f IN-USE,SIGNAL,SECURITY,SSID device wifi list ifname " .. aura.quote(iface) .. " --rescan yes 2>&1"
		aura.run(cmd, function(out, ok)
			if not ok then
				return cb(nmCheck(out, ok))
			end
			local list = {}
			for _, f in ipairs(nmRows(out)) do
				local n = { ssid = f[4], current = f[1] == "*", signal = tonumber(f[2]) or 0 }
				n.id, n.known = saved[n.ssid], saved[n.ssid] ~= nil
				local s = f[3]
				if s == "" or s == "--" or s:match("^OWE") then
					n.sec = "open"
				elseif has(s, "802.1X") or has(s, "WEP") then
					n.sec = "unknown"
				else
					n.sec = "psk"
				end
				list[#list + 1] = n
			end
			cb(nil, tidy(list))
		end)
	end)
end

local function nmConnect(iface, n, password, cb)
	if n.known then
		local cmd = "LC_ALL=C nmcli connection up uuid " .. aura.quote(n.id) .. " ifname " .. aura.quote(iface) .. " 2>&1"
		return nmCall(cmd, cb)
	end
	local cmd = "LC_ALL=C nmcli --ask device wifi connect " .. aura.quote(n.ssid) .. " ifname " .. aura.quote(iface) .. " 2>&1"
	nmCall(cmd, cb, password .. "\n")
end

local nm = {
	current = nmCurrent,
	scan = nmScan,
	connect = nmConnect,
	disconnect = function(iface, cb)
		nmCall("LC_ALL=C nmcli device disconnect " .. aura.quote(iface) .. " 2>&1", cb)
	end,
	radio = function(_, on, cb)
		nmCall("LC_ALL=C nmcli radio wifi " .. (on and "on" or "off") .. " 2>&1", cb)
	end,
}

-- --- wpa_cli ---

local function hasFail(s)
	for _, line in ipairs(splitLines(s)) do
		if starts(bare(line), "FAIL") then
			return true
		end
	end
	return false
end

-- wpaFailText is the text for a wpa_cli that failed: its last line, or a fixed message
local function wpaFailText(s)
	local msg = lastLine(s)
	if msg ~= "" and not msg:match("^exit status") then
		return msg
	end
	return errNoAnswer
end

-- wpaCall runs one wpa_cli command and calls cb(err, reply)
local function wpaCall(iface, arg, cb)
	aura.run("wpa_cli -i " .. aura.quote(iface) .. " " .. arg .. " 2>&1", function(out, ok)
		local s = trim(out)
		if not ok then
			return cb(wpaFailText(s))
		end
		if hasFail(s) then
			return cb(refused(arg:match("^(%S+)")))
		end
		cb(nil, s)
	end)
end

local function wpaSecurity(flags)
	local p, s = has(flags, "PSK"), has(flags, "SAE")
	if p and s then return "psksae" end
	if p then return "psk" end
	if s then return "sae" end
	if has(flags, "EAP") or has(flags, "WEP") or has(flags, "OWE") or has(flags, "WPA") or has(flags, "RSN") then
		return "unknown"
	end
	return "open"
end

-- wpaSaved calls cb(err, list) with the networks that wpa_supplicant knows
local function wpaSaved(iface, cb)
	wpaCall(iface, "list_networks", function(err, out)
		if err then
			return cb(err)
		end
		local lines = splitLines(out)
		local start = 1
		for i, line in ipairs(lines) do
			if has(line, "network id") then
				start = i + 1
				break
			end
		end
		local list = {}
		for i = start, #lines do
			local f = {}
			for part in (lines[i] .. "\t"):gmatch("([^\t]*)\t") do f[#f + 1] = part end
			if #f >= 4 then
				list[#list + 1] = {
					id = f[1],
					ssid = unescape(f[2]),
					current = has(f[4], "[CURRENT]"),
					disabled = has(f[4], "[DISABLED]"),
				}
			end
		end
		cb(nil, list)
	end)
end

local function parseScan(reply, saved)
	local list = {}
	for _, line in ipairs(splitLines(reply)) do
		-- bssid, frequency, signal, flags, ssid
		local _, _, signal, flags, ssid = line:match("^([^\t]*)\t([^\t]*)\t([^\t]*)\t([^\t]*)\t(.*)$")
		if signal then
			ssid = unescape(ssid)
			local n = { ssid = ssid, sec = wpaSecurity(flags), signal = tonumber(signal) or 0 }
			for _, s in ipairs(saved) do
				if s.ssid == ssid then
					n.id, n.known = s.id, true
					n.current = s.current or n.current
				end
			end
			list[#list + 1] = n
		end
	end
	return tidy(list)
end

local function wpaCurrent(iface, cb)
	wpaSaved(iface, function(err, list)
		if err then
			return cb("")
		end
		for _, s in ipairs(list) do
			if s.current then
				return cb(s.ssid)
			end
		end
		cb("")
	end)
end

-- wpaWait starts wpa_cli and sends cmd. It waits for OK, then for an event that accept
-- takes, or for limit seconds. A FAIL is an error only when strict is set.
-- cb(err, event) runs once: err when wpa_cli refused or did not answer, event nil at the time limit.
local function wpaWait(iface, cmd, limit, strict, accept, cb)
	local finished, pending, closed, timer = false, true, false, nil
	local proc
	local function finish(err, event)
		if finished then return end
		finished = true
		if timer then timer() end
		if not closed then
			closed = true
			proc:stop()
		end
		cb(err, event)
	end
	proc = aura.start("wpa_cli -i " .. aura.quote(iface) .. " 2>&1", function(line)
		if closed then return end
		if line == nil then
			closed = true
			if pending then
				return finish(errNoAnswer)
			end
			return finish()
		end
		local text = bare(line)
		local ev = text:match("^<[^>]+>(.*)$")
		if ev then
			if not pending and accept(ev) then
				finish(nil, ev)
			end
		elseif pending and (text == "OK" or starts(text, "FAIL")) then -- FAIL-BUSY too, while it joins
			pending = false
			if text ~= "OK" and strict then
				return finish(refused(cmd:match("^(%S+)")))
			end
			timer()
			timer = aura.after(limit, function() finish() end)
		end
	end)
	timer = aura.after(3, function() finish(errNoAnswer) end)
	proc:write(cmd .. "\n")
end

-- wpaConfigure sets the network id; the password goes only on standard input
local function wpaConfigure(iface, id, n, password, cb)
	local set = {}
	local function add(name, value)
		set[#set + 1] = "set_network " .. id .. " " .. name .. " " .. value
	end
	local quoted = '"' .. password .. '"'
	add("ssid", hex(n.ssid))
	if n.sec == "open" then
		add("key_mgmt", "NONE")
	elseif n.sec == "psk" then
		add("psk", quoted)
		add("key_mgmt", "WPA-PSK")
	elseif n.sec == "sae" then
		add("sae_password", quoted)
		add("key_mgmt", "SAE")
		add("ieee80211w", "2")
	elseif n.sec == "psksae" then
		add("psk", quoted)
		add("key_mgmt", "WPA-PSK\tSAE")
		add("ieee80211w", "1")
	end
	aura.run("wpa_cli -i " .. aura.quote(iface) .. " 2>&1", function(out, ok)
		local s = trim(out)
		if hasFail(s) then
			return cb(refused("SET_NETWORK"))
		end
		if ok then
			return cb(nil)
		end
		cb(wpaFailText(s))
	end, table.concat(set, "\n") .. "\n")
end

local function wpaAdd(iface, n, password, cb)
	wpaCall(iface, "add_network", function(err, out)
		if err then
			return cb(err)
		end
		local id = trim(out):match("(%d+)%s*$")
		if not id then
			return cb(refused("ADD_NETWORK"))
		end
		wpaConfigure(iface, id, n, password, function(cerr)
			if cerr then
				return wpaCall(iface, "remove_network " .. id, function() cb(cerr) end)
			end
			cb(nil, id)
		end)
	end)
end

-- wpaAssociate selects the network id and waits until it is connected, or refused for the password
local function wpaAssociate(iface, id, cb)
	wpaWait(iface, "select_network " .. id, 25, true, function(text)
		return (starts(text, "CTRL-EVENT-CONNECTED") and has(text, "[id=" .. id .. " "))
			or (starts(text, "CTRL-EVENT-SSID-TEMP-DISABLED id=" .. id .. " ") and has(text, "reason=WRONG_KEY"))
	end, function(err, event)
		if err then return cb(err) end
		if not event then return cb(errTimeout) end
		if starts(event, "CTRL-EVENT-CONNECTED") then return cb(nil) end
		cb(errPassword)
	end)
end

-- wpaScan asks for a scan, waits for its results, or for 8 seconds, and calls cb(err, nets)
local function wpaScan(iface, cb)
	local function done(text)
		return starts(text, "CTRL-EVENT-SCAN-RESULTS") or starts(text, "CTRL-EVENT-SCAN-FAILED")
	end
	wpaWait(iface, "scan", 8, false, done, function(err)
		if err then return cb(err) end
		wpaCall(iface, "scan_results", function(err2, reply)
			if err2 then return cb(err2) end
			wpaSaved(iface, function(err3, saved)
				if err3 then return cb(err3) end
				cb(nil, parseScan(reply, saved))
			end)
		end)
	end)
end

-- wpaRestore enables again the saved networks from i on, but not id, and not the disabled ones
local function wpaRestore(iface, saved, id, i, cb)
	local s = saved[i]
	if not s then
		return cb()
	end
	if s.id ~= id and not s.disabled then
		wpaCall(iface, "enable_network " .. s.id, function()
			wpaRestore(iface, saved, id, i + 1, cb)
		end)
	else
		wpaRestore(iface, saved, id, i + 1, cb)
	end
end

local function wpaConnect(iface, n, password, cb)
	wpaSaved(iface, function(err, saved)
		if err then return cb(err) end
		local function connectId(id)
			wpaAssociate(iface, id, function(cerr)
				local function finish()
					if cerr or n.known then return cb(cerr) end
					wpaCall(iface, "save_config", function(serr) cb(serr and errNotSaved) end)
				end
				local function restore()
					wpaRestore(iface, saved, id, 1, finish)
				end
				-- a new network that did not join is removed again
				if cerr and not n.known then
					wpaCall(iface, "remove_network " .. id, restore)
				else
					restore()
				end
			end)
		end
		if n.known then
			return connectId(n.id)
		end
		wpaAdd(iface, n, password, function(aerr, id)
			if aerr then return cb(aerr) end
			connectId(id)
		end)
	end)
end

local wpa = {
	current = wpaCurrent,
	scan = wpaScan,
	connect = wpaConnect,
	disconnect = function(iface, cb)
		wpaCall(iface, "disconnect", cb)
	end,
	radio = function(iface, on, cb)
		setRadio(on, function(err)
			if err or not on then return cb(err) end
			wpaCall(iface, "reconnect", cb)
		end)
	end,
}

-- none is for a Wi-Fi without a program
local none = {
	current = function(_, cb) cb("") end,
	scan = function(_, cb) cb(errNoWifi) end,
	connect = function(_, _, _, cb) cb(errNoWifi) end,
	disconnect = function(_, cb) cb(errNoWifi) end,
	radio = function(_, on, cb) setRadio(on, cb) end,
}

-- withProgram calls cb with the program that runs the Wi-Fi of iface: NetworkManager if it runs,
-- else wpa_supplicant if wpa_cli is there, else none
local function withProgram(iface, cb)
	if iface == "" then
		return cb(none)
	end
	local nmcheck = "command -v nmcli >/dev/null 2>&1 && LC_ALL=C nmcli -t -f RUNNING general 2>/dev/null"
	aura.run(nmcheck, function(out, ok)
		if ok and trim(out) == "running" then
			return cb(nm)
		end
		aura.run("command -v wpa_cli >/dev/null 2>&1", function(_, okw)
			cb(okw and wpa or none)
		end)
	end)
end

-- --- widget state ---

local function snapshot()
	return { on = st.radio.on, ssid = st.ssid, connected = st.connected }
end

local function changed(old)
	return st.radio.on ~= old.on or st.ssid ~= old.ssid or st.connected ~= old.connected
end

local function refresh()
	if st.refreshing then return end
	st.refreshing = true
	local function settle(old)
		st.refreshing = false
		if changed(old) then aura.redraw() end
	end
	withIface(function(iface)
		readRadio(iface, function(radio)
			local old = snapshot()
			st.radio = radio
			if not radio.on or iface == "" then
				st.connected, st.ssid = false, ""
				return settle(old)
			end
			st.connected = isConnected(iface)
			if not st.connected then
				st.ssid = ""
				return settle(old)
			end
			withProgram(iface, function(prog)
				prog.current(iface, function(ssid)
					old = snapshot()
					st.ssid = ssid
					settle(old)
				end)
			end)
		end)
	end)
end

local function scan()
	if st.scanning then return end
	st.scanning = true
	withIface(function(iface)
		readRadio(iface, function(radio)
			st.radio = radio
			if not radio.on then
				st.scanning = false
				return
			end
			withProgram(iface, function(prog)
				prog.scan(iface, function(err, nets)
					st.scanning = false
					if err then
						st.err = err
					else
						st.nets, st.ssid = nets, ""
						if #nets > 0 and nets[1].current then
							st.ssid = nets[1].ssid
						end
					end
					aura.redraw()
				end)
			end)
		end)
	end)
end

-- lookAgain forgets the networks after a change, and looks for them at once if the menu is open.
local function lookAgain()
	st.nets = {}
	refresh()
	if st.open then
		scan()
	end
	aura.redraw()
end

-- wifiDo runs action(iface, prog, done) and looks again when done
local function wifiDo(action)
	st.err = ""
	aura.redraw()
	withIface(function(iface)
		withProgram(iface, function(prog)
			action(iface, prog, function(err)
				st.busy = ""
				if err then
					st.err = err
				end
				lookAgain()
			end)
		end)
	end)
end

local function join(n, password)
	st.busy = n.ssid
	wifiDo(function(iface, prog, done)
		prog.connect(iface, n, password, done)
	end)
end

local function disconnect()
	wifiDo(function(iface, prog, done)
		prog.disconnect(iface, done)
	end)
end

local function switchRadio(on)
	st.err = ""
	aura.redraw()
	withIface(function(iface)
		withProgram(iface, function(prog)
			prog.radio(iface, on, function(err)
				local function apply()
					st.busy = ""
					if err then
						st.err = err
					end
					lookAgain()
				end
				-- the radio needs a moment before the networks can be seen
				if not err and on then
					aura.after(2, apply)
				else
					apply()
				end
			end)
		end)
	end)
end

local function chars(s)
	local n, i = 0, 1
	while i <= #s do
		local b = s:byte(i)
		if b < 0xc0 then i = i + 1
		elseif b < 0xe0 then i = i + 2
		elseif b < 0xf0 then i = i + 3
		else i = i + 4 end
		n = n + 1
	end
	return n
end

local function needsPassword(n)
	return not n.known and (n.sec == "psk" or n.sec == "sae" or n.sec == "psksae")
end

local function choose(c, n)
	if not needsPassword(n) then
		return join(n, "")
	end
	aura.ask(c, {
		title = "Password for " .. printable(n.ssid),
		action = "connect",
		secret = true,
		max = 64,
		check = function(text)
			local n = chars(text)
			if n < 8 or n > 63 then
				return "8 to 63 characters"
			end
		end,
		done = function(text)
			join(n, text)
		end,
	})
end

local function menuEntries(c)
	local r, list = st.radio, {}
	if st.err ~= "" then
		list[#list + 1] = { label = st.err, tone = "alert" }
	end
	if st.busy ~= "" then
		list[#list + 1] = { label = "Connecting to " .. printable(st.busy) .. "…", tone = "faint" }
	end
	if r.on and st.connected then
		local label = "Disconnect"
		if st.ssid ~= "" then
			label = label .. " from " .. printable(st.ssid)
		end
		list[#list + 1] = { label = label, run = disconnect }
	end
	if r.hard then
		list[#list + 1] = { label = "Blocked by a hardware switch", tone = "faint" }
	elseif r.on then
		list[#list + 1] = { label = "Turn Wi-Fi off", run = function() switchRadio(false) end }
	else
		list[#list + 1] = { label = "Turn Wi-Fi on", run = function() switchRadio(true) end }
	end
	if not r.on then
		return list
	end
	list[#list + 1] = {}
	for _, n in ipairs(st.nets) do
		local e = { label = printable(n.ssid), marked = n.current }
		if not n.current then
			if n.known then
				e.hint = "saved"
			elseif n.sec == "open" then
				e.hint = "open"
			elseif n.sec == "unknown" then
				e.hint, e.tone = "not supported", "faint"
			end
			if e.tone ~= "faint" and st.busy == "" then
				e.run = function() choose(c, n) end
			end
		end
		list[#list + 1] = e
	end
	if st.scanning then
		list[#list + 1] = { label = "Scanning…", tone = "faint" }
	elseif #st.nets == 0 and st.err == "" then
		list[#list + 1] = { label = "No networks found", tone = "faint" }
	end
	return list
end

local function menuOpen(c, open)
	st.open = open
	if open then
		refresh()
		scan()
	else
		st.err = ""
		aura.redraw()
	end
end

local function draw(c)
	local r = st.radio
	local col = c.theme.text
	local dim = ""
	if st.busy ~= "" and r.on then
		col = c.theme.accent
	elseif not r.on or not st.connected then
		dim = ' opacity="0.4"'
	end
	local off = not r.on
	local out = {}
	local function add(s) out[#out + 1] = s end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 100 100">', c.w, c.h))
	add(string.format('<circle cx="50" cy="84" r="7.5" fill="%s"%s/>', col, dim))
	for _, rad in ipairs({ 25, 45, 65 }) do
		local dx = rad * 0.7071
		add(string.format('<path d="M %g %g A %d %d 0 0 1 %g %g" fill="none" stroke="%s" stroke-width="7"%s/>', 50 - dx, 84 - dx, rad, rad, 50 + dx, 84 - dx, col, dim))
	end
	if off then
		add(string.format('<line x1="14" y1="14" x2="86" y2="86" stroke="%s" stroke-width="7" stroke-linecap="round"/>', c.theme.text))
	end
	if st.err ~= "" then
		add('<circle cx="84" cy="80" r="13" fill="#e5484d"/>')
	end
	add('</svg>')
	return table.concat(out)
end

local function tip(c, part)
	local r = st.radio
	if st.busy ~= "" then
		return "Connecting to " .. printable(st.busy) .. "…"
	elseif st.err ~= "" then
		return "Wi-Fi: " .. st.err
	elseif not r.on then
		return "Wi-Fi is off"
	elseif not st.connected then
		return "Wi-Fi: not connected"
	elseif st.ssid ~= "" then
		return "Wi-Fi: " .. printable(st.ssid)
	end
	return "Wi-Fi: connected"
end

local function click(c, part, button)
	if button == "left" then
		aura.open_menu(c)
	end
end

aura.every(3, refresh)
refresh()

return { draw = draw, width = function(c, height, most) return math.min(most, height) end,
	tip = tip, click = click, menu = menuEntries, menu_open = menuOpen }
