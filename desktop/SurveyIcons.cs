using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using System.Windows.Shapes;

namespace Volna
{
    internal sealed partial class Desktop
    {
        // Local vector marks. Always build a new element for each visual parent.
        private static FrameworkElement ServiceIcon(string id, double size)
        {
            var c = new Canvas { Width = 24, Height = 24, UseLayoutRounding = false };
            void Shape(string data, string color, double width = 0, double angle = 0)
            {
                var g = Geometry.Parse(data);
                g.Freeze();
                var path = new Path { Data = g, StrokeThickness = width, StrokeLineJoin = PenLineJoin.Round,
                    StrokeStartLineCap = PenLineCap.Round, StrokeEndLineCap = PenLineCap.Round };
                var property = width == 0 ? System.Windows.Shapes.Shape.FillProperty : System.Windows.Shapes.Shape.StrokeProperty;
                if (color.StartsWith("#")) path.SetValue(property, ColorBrush(color));
                else path.SetResourceReference(property, color);
                if (angle != 0) path.RenderTransform = new RotateTransform(angle, 12, 12);
                c.Children.Add(path);
            }
            void Disk(string color) => Shape("M12 0.6 A11.4 11.4 0 1 1 11.99 0.6 Z", color);
            switch (id)
            {
                case "youtube":
                    Shape("M5 3.5 H19 Q24 3.5 24 8.5 V15.5 Q24 20.5 19 20.5 H5 Q0 20.5 0 15.5 V8.5 Q0 3.5 5 3.5Z", "#FF0033");
                    Shape("M9.6 8 L16.4 12 9.6 16Z", "#FFFFFF");
                    break;
                case "discord":
                    Shape("M5 4.7 Q7.4 3.6 9.4 3.3 L10 4.8 Q12 4.5 14 4.8 L14.7 3.3 Q17 3.6 19 4.7 C22 9 23 13 23 17 Q20.6 19.3 17.1 20.2 L15.6 18 17.7 17 17.1 16.4 Q12 18.7 6.9 16.4 L6.3 17 8.4 18 6.9 20.2 Q3.4 19.3 1 17 C1 13 2 9 5 4.7Z", "#6975FF");
                    Shape("M8.2 10 A1.9 2.2 0 1 1 8.19 10 M15.8 10 A1.9 2.2 0 1 1 15.79 10", "#FFFFFF");
                    break;
                case "telegram":
                    Disk("#209FDF");
                    Shape("M5 11.3 L18.2 6.5 Q19.4 6 19 7.6 L16.8 17.6 Q16.5 18.8 15.4 18 L10.8 14.5 Q10 13.9 10.9 13 L16.1 8.9 8.9 13.4 5 12.2 Q3.8 11.9 5 11.3Z", "#FFFFFF");
                    break;
                case "chatgpt":
                    Disk("#0BA78B");
                    for (int i = 0; i < 6; i++)
                        Shape("M9.3 13.6 V8.4 L14 5.7 A4.2 4.2 0 0 1 20 9.8", "#FFFFFF", 1.25, 60*i);
                    break;
                case "claude":
                    for (int i = 0; i < 16; i++)
                        Shape(i % 3 == 0 ? "M12 12 L12 1.4" : "M12 12 L12 3.4", "#DE7952", 2.2, 22.5 * i);
                    break;
                case "gemini": case "studio":
                    var star = new Path { Data = Geometry.Parse("M12 0 Q13.5 10 24 12 Q13.5 14 12 24 Q10.5 14 0 12 Q10.5 10 12 0Z"),
                        Fill = new LinearGradientBrush(Color.FromRgb(237, 112, 137), Color.FromRgb(51, 142, 255), 52) };
                    c.Children.Add(star);
                    if (id == "studio") Shape("M19 0 Q19.4 4 23.8 4.5 Q19.4 5 19 9 Q18.6 5 14.5 4.5 Q18.6 4 19 0Z", "Accent");
                    break;
                case "perplexity":
                    Shape("M2 8 H22 V20 H17 M7 20 H2Z M7 8 V2 L12 6 17 2 V8 M12 1 V23 M12 10 L7 15 V22 L12 17 17 22 V15Z", "#0EA1A9", 1.6);
                    break;
                case "github":
                    Disk("Ink");
                    Shape("M9 23 V19 Q9 18 10 17 C6 17 4.5 15 4.5 11 Q4.5 9 6 7.5 Q5 5 6 4 L9.5 5.5 Q12 4.8 14.5 5.5 L18 4 Q19 5 18 7.5 Q19.5 9 19.5 11 C19.5 15 18 17 14 17 Q15 18 15 19 V23Z", "Surface");
                    Shape("M9.5 20 Q6 21 5 18 L3.7 17", "Surface", 1.3);
                    break;
                case "gitlab":
                    Shape("M1 14 L4.5 2 8 10 H16 L19.5 2 23 14 12 22Z", "#F87528");
                    Shape("M4.5 2 L8 10 H16 L19.5 2 21.7 10 12 22 2.3 10Z", "#E4432F");
                    break;
                case "npm":
                    Shape("M0 6 H24 V16 H12 V18 H7.7 V16 H0Z M2 8 V14 H3.8 V9.8 H4.8 V14 H6.5 V8Z M8 8 V16 H9.8 V14 H12.7 V8Z M9.8 9.8 H11 V12 H9.8Z M14 8 V14 H15.8 V9.8 H17 V14 H19 V9.8 H20 V14 H22 V8Z", "#D8443B");
                    break;
                case "pypi":
                    Shape("M7 3 Q7 1 12 1 Q17 1 17 3 V9 Q17 11 15 11 H9 Q6 11 6 15 V17 H4 Q1 17 1 12 Q1 7 4 7 H12 V6 H7Z M9.5 3 A1 1 0 1 1 9.49 3", "#388CD2");
                    Shape("M17 21 Q17 23 12 23 Q7 23 7 21 V15 Q7 13 9 13 H15 Q18 13 18 9 V7 H20 Q23 7 23 12 Q23 17 20 17 H12 V18 H17Z M14.5 19 A1 1 0 1 1 14.49 19", "#F0C244");
                    break;
                case "cursor":
                    Shape("M12 1 L22 6.5 V17.5 L12 23 2 17.5 V6.5Z M3.5 7 L12 21 20.5 7Z", "Ink");
                    Shape("M3.5 7 L12 12 20.5 7 M12 12 V21", "Ink", 1.5);
                    break;
                case "copilot":
                    Shape("M5 12 V8 C5 4 9 4 12 6 C15 4 19 4 19 8 V12 Q12 15 5 12Z M12 6 V13 M4 10 Q1 10 1 13 V16 H4 V18 Q12 23 20 18 V16 H23 V13 Q23 10 20 10 M9 15 V17 M15 15 V17", "Ink", 1.8);
                    break;
                case "steam":
                    Disk("#236299");
                    Shape("M1.5 13 L8 16 M10 15 L14.2 9.6 M11.4 17 L16.5 12 M16.5 4 A4 4 0 1 1 16.49 4 M8.7 13 A3.4 3.4 0 1 1 8.69 13", "#FFFFFF", 1.85);
                    Shape("M16.5 6 A2 2 0 1 1 16.49 6 M8.7 14.3 A2 2 0 1 1 8.69 14.3", "#FFFFFF");
                    break;
                case "epic":
                    Shape("M3 2 H21 V18 L12 23 3 18Z", "Ink");
                    Shape("M6 6 V13 H9 M6 6 H9 M6 9 H8.5 M11 13 V6 H13 V10 H11 M15.5 6 V13 M19 6 H17.5 V13 H19 M8 16 H16", "Surface", 1.3);
                    break;
                case "gog":
                    Shape("M2 5 H22 V19 H2Z", "#9250D9");
                    Shape("M7 9 H4 V15 H7 V12 H6 M10 9 H13 V15 H10Z M19 9 H16 V15 H19 V12 H18", "#FFFFFF", 1.5);
                    break;
                case "ai":
                    Shape("M9 4 Q9 13 1 14 Q9 15 9 23 Q10 15 18 14 Q10 13 9 4Z M18 1 V9 M14 5 H22", "Accent", 1.7);
                    break;
                default:
                    Shape("M12 2 A10 10 0 1 1 11.99 2 M12 2 A4.5 10 0 1 1 11.99 2 M2 12 H22", "Accent", 1.7);
                    break;
            }
            return new Viewbox { Width = size, Height = size, Child = c, IsHitTestVisible = false };
        }
    }
}
