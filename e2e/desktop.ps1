<#
.SYNOPSIS
  Real mouse and keyboard input for desktop.mjs, and what Windows reports back.
#>
param([string]$do, [int]$target, $a, $b, [string]$work = $env:LATCH_TEST_DIR)
$ErrorActionPreference='Stop'
$dll = Join-Path $work "win.dll"
if(-not (Test-Path $dll)){ Add-Type -OutputAssembly $dll -TypeDefinition @'
using System;using System.Text;using System.Collections.Generic;using System.Runtime.InteropServices;using System.Threading;
public struct R{public int L,T,Rt,B;} public struct P{public int X,Y;}
[StructLayout(LayoutKind.Sequential)]public struct NID{public int size;public IntPtr hwnd;public int id;public Guid g;}
public static class U{
[DllImport("user32.dll")]public static extern bool SetProcessDpiAwarenessContext(IntPtr v);
[DllImport("user32.dll",CharSet=CharSet.Unicode)]public static extern IntPtr FindWindowEx(IntPtr p,IntPtr a,string c,string t);
[DllImport("user32.dll")]public static extern uint GetWindowThreadProcessId(IntPtr h,out int p);
[DllImport("user32.dll")]public static extern bool IsWindowVisible(IntPtr h);
[DllImport("user32.dll")]public static extern bool GetWindowRect(IntPtr h,out R r);
[DllImport("user32.dll")]public static extern bool IsIconic(IntPtr h);
[DllImport("user32.dll")]public static extern IntPtr GetForegroundWindow();
[DllImport("user32.dll")]public static extern bool RegisterHotKey(IntPtr h,int id,uint m,uint k);
[DllImport("user32.dll")]public static extern void keybd_event(byte k,byte s,uint f,UIntPtr e);
[DllImport("user32.dll")]public static extern void mouse_event(uint f,int x,int y,int d,UIntPtr e);
[DllImport("user32.dll")]public static extern bool SetCursorPos(int x,int y);
[DllImport("user32.dll")]public static extern bool GetCursorPos(out P p);
[DllImport("user32.dll")]public static extern IntPtr SendMessage(IntPtr h,uint m,IntPtr w,IntPtr l);
[DllImport("user32.dll")]public static extern int GetMenuItemCount(IntPtr m);
[DllImport("user32.dll",CharSet=CharSet.Unicode)]public static extern int GetMenuString(IntPtr m,uint i,StringBuilder s,int n,uint f);
[DllImport("user32.dll")]public static extern bool GetMenuItemRect(IntPtr h,IntPtr m,uint i,out R r);
[DllImport("shell32.dll")]public static extern int Shell_NotifyIconGetRect(ref NID n,out R r);
public static IntPtr Find(string c,int pid){IntPtr h=IntPtr.Zero;while((h=FindWindowEx(IntPtr.Zero,h,c,null))!=IntPtr.Zero){int p;GetWindowThreadProcessId(h,out p);if(p==pid)return h;}return h;}
public static R Icon(int pid){var n=new NID();n.size=Marshal.SizeOf(typeof(NID));n.hwnd=Find("LatchShell",pid);n.id=1;R r;int hr=Shell_NotifyIconGetRect(ref n,out r);if(hr<0)throw new Exception("no tray icon "+hr.ToString("x"));return r;}
public static bool Overflow(){var h=FindWindowEx(IntPtr.Zero,IntPtr.Zero,"TopLevelWindowForOverflowXamlIsland",null);return h!=IntPtr.Zero&&IsWindowVisible(h);}
public static void Click(R r,bool right){P o;GetCursorPos(out o);SetCursorPos((r.L+r.Rt)/2,(r.T+r.B)/2);Thread.Sleep(120);mouse_event(right?8u:2u,0,0,0,UIntPtr.Zero);Thread.Sleep(30);mouse_event(right?16u:4u,0,0,0,UIntPtr.Zero);Thread.Sleep(120);SetCursorPos(o.X,o.Y);}
public static void Keys(byte[] k){foreach(var x in k){keybd_event(x,0,0,UIntPtr.Zero);Thread.Sleep(15);}Array.Reverse(k);foreach(var x in k){keybd_event(x,0,2,UIntPtr.Zero);Thread.Sleep(15);}}
}
'@ }
Add-Type -Path $dll; [void][U]::SetProcessDpiAwarenessContext(-4)
function State { $h=[U]::Find('LatchWindow',$target); "visible=$([U]::IsWindowVisible($h)) front=$([U]::GetForegroundWindow() -eq $h) min=$([U]::IsIconic($h))" }
switch($do){
 'state' { State }
 'keys'  { [U]::Keys([byte[]]($a -split ',')); Start-Sleep -Milliseconds 450; State }
 'free'  { [U]::RegisterHotKey(0,9,[uint32]$a,[uint32]$b) }
 # For an icon in the overflow area, Windows reports the arrow that opens it.
 'click' { if(-not [U]::Overflow()){ [U]::Click([U]::Icon($target),$false); Start-Sleep -Milliseconds 700 }
           if([U]::Overflow()){ [U]::Click([U]::Icon($target),$a -eq 'right') }
           elseif($a -eq 'right'){ [U]::Click([U]::Icon($target),$true) }
           Start-Sleep -Milliseconds 700
           if($a -ne 'right'){ State } }
 'menu'  { $h=[U]::Find('#32768',$target); if($h -eq 0 -or -not [U]::IsWindowVisible($h)){'no menu';break}
           $m=[U]::SendMessage($h,0x1E1,0,0); $n=[U]::GetMenuItemCount($m)
           for($i=0;$i -lt $n;$i++){ $t=[Text.StringBuilder]::new(64); [void][U]::GetMenuString($m,$i,$t,64,0x400); $t="$t"; if($a){ if($t -eq $a){ $r=[R]::new(); [void][U]::GetMenuItemRect(0,$m,$i,[ref]$r); [U]::Click($r,$false); Start-Sleep -Milliseconds 700; "clicked $t" } } else { "[$t]" } } }
 'front' { $h=[U]::GetForegroundWindow(); $q=0; [void][U]::GetWindowThreadProcessId($h,[ref]$q); "$((Get-Process -Id $q).Name) $q visible=$([U]::IsWindowVisible($h))" }
 'close' { [void][U]::SendMessage([U]::Find('LatchWindow',$target),0x10,0,0); Start-Sleep -Milliseconds 450; State }
 # Types only while the expected program is in front, so nothing lands elsewhere.
 'type'  { $q=0; [void][U]::GetWindowThreadProcessId([U]::GetForegroundWindow(),[ref]$q)
           if($q -ne $target){ throw "program $target is not in front, $((Get-Process -Id $q).Name) is" }
           foreach($combo in $a -split ' '){ [U]::Keys([byte[]]($combo -split ',')); Start-Sleep -Milliseconds 60 } }
 # A small window that records what is typed into it.
 'target' { Add-Type -AssemblyName System.Windows.Forms
           $f=[Windows.Forms.Form]@{Text='Latch test target';Width=380;Height=120;TopMost=$true;StartPosition='Manual';Location=[Drawing.Point]::new(40,40)}
           $t=[Windows.Forms.TextBox]@{Dock='Fill';Multiline=$true}; $t.Add_TextChanged({ Set-Content (Join-Path $work 'typed.txt') $t.Text -NoNewline })
           $f.Controls.Add($t); $f.Add_Shown({ $f.Activate(); $t.Focus(); Set-Content (Join-Path $work 'typed.txt') '' -NoNewline }); [void]$f.ShowDialog() }
 'focus' { $h=[U]::FindWindowEx(0,0,[NullString]::Value,'Latch test target'); $r=[R]::new(); [void][U]::GetWindowRect($h,[ref]$r); $r.T+=30; [U]::Click($r,$false); Start-Sleep -Milliseconds 200 }
}
