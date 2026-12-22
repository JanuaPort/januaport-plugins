param([string]$Art)
if ($Art -eq 'winforms') {
  Add-Type -AssemblyName System.Windows.Forms
  $f = New-Object Windows.Forms.Form; $f.Text = 'D1-winforms'; $f.Width = 700; $f.Height = 450
  $l = New-Object Windows.Forms.Label; $l.Text = 'Rechnungsnummer'; $l.Name = 'lblNr'; $l.Top = 10
  $t = New-Object Windows.Forms.TextBox; $t.Text = 'GEHEIM-FELD'; $t.Name = 'txtNr'; $t.Top = 40
  $o = New-Object Windows.Forms.TextBox; $o.Text = 'GEHEIM-OHNE-FELDNAME'; $o.Name = 'txtOhne'; $o.Top = 40; $o.Left = 300
  $b = New-Object Windows.Forms.Button; $b.Text = 'Buchen'; $b.Name = 'btnBuchen'; $b.Top = 80
  $g = New-Object Windows.Forms.DataGridView; $g.Name = 'grid'; $g.Top = 120; $g.Width = 600
  [void]$g.Columns.Add('kunde', 'Kunde'); [void]$g.Rows.Add('GEHEIM-ZEILE')
  $f.Controls.AddRange(@($l, $t, $b, $g, $o)); [void]$f.ShowDialog()
} else {
  Add-Type -AssemblyName PresentationFramework
  [xml]$x = '<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml" Title="D1-wpf" Width="500" Height="300"><StackPanel><TextBlock Text="GEHEIM-Kunde Muster"/><TextBox x:Name="txtNr" AutomationProperties.Name="Rechnungsnummer" Text="GEHEIM-FELD"/><Button x:Name="btnBuchen" Content="Buchen"/></StackPanel></Window>'
  [void][Windows.Markup.XamlReader]::Load((New-Object Xml.XmlNodeReader $x)).ShowDialog()
}
